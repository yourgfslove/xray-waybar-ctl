package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yourgfslove/xray-waybar-ctl/internal/server"
	"github.com/yourgfslove/xray-waybar-ctl/internal/store"
	"github.com/yourgfslove/xray-waybar-ctl/internal/tester"
	"github.com/yourgfslove/xray-waybar-ctl/internal/xrayconfig"
)

func route(address string) server.Server {
	return server.Server{
		Name: "chosen", UUID: "00000000-0000-0000-0000-000000000001",
		Protocol: "vless", Address: address, Port: 443, Security: "tls", Network: "xhttp",
		SNI: "sni.example", Host: "cdn.example", Path: "/x", Raw: "private-link",
	}
}

func TestCandidatesPinIPv4PreserveTLS(t *testing.T) {
	s := route("upstream.example")
	fallback := route("backup.example")
	fallback.SNI = ""
	s.XHTTPAlternates = []server.Server{fallback}
	lookup := func(_ context.Context, network, host string) ([]netip.Addr, error) {
		if network != "ip4" {
			t.Fatal(network)
		}
		ip := "1.1.1.1"
		if host == fallback.Address {
			ip = "9.9.9.9"
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr(ip)}, nil
	}
	rs := candidates(t.Context(), s, lookup)
	if len(rs) != 2 || rs[0].Address != "1.1.1.1" || rs[0].SNI != s.SNI ||
		rs[1].Address != "9.9.9.9" || rs[1].SNI != fallback.Address {
		t.Fatal("address resolution changed TLS identity")
	}
	for _, r := range rs {
		if r.Host != s.Host || r.Path != s.Path || r.Raw != "" || len(r.XHTTPAlternates) != 0 {
			t.Fatal("incorrect standalone transport")
		}
	}
	if s.Address != "upstream.example" || len(s.XHTTPAlternates) != 1 {
		t.Fatal("mutated subscription")
	}
}

func TestRejectUnsafePaths(t *testing.T) {
	s := route("1.1.1.1")
	unrelated, insecure, split, plain := s, s, s, s
	unrelated.UUID = "other"
	insecure.AllowInsecure = true
	split.XHTTPExtra = map[string]json.RawMessage{"downloadSettings": json.RawMessage(`{"address":"other.example"}`)}
	plain.Security = "none"
	s.Address = "127.0.0.1"
	s.XHTTPAlternates = []server.Server{
		unrelated, insecure, split, plain, route("::1"), route("10.0.0.1"), route("169.254.1.1"), route("100.64.0.1"),
		route("0.1.2.3"), route("192.0.2.15"), route("198.18.1.1"), route("224.0.0.1"), route("240.0.0.1"),
	}
	lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(host)}, nil
	}
	if got := candidates(t.Context(), s, lookup); len(got) != 0 {
		t.Fatal("unexpected candidate")
	}
}

func staging(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	s := route("1.1.1.1")
	s.XHTTPAlternates = []server.Server{route("8.8.8.8"), route("9.9.9.9")}
	other := route("1.0.0.1")
	other.Name = "not selected"
	if err := store.SaveCache(filepath.Join(dir, "servers.json"), &store.Cache{Servers: []server.Server{other, s}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "selected"), []byte(s.Name+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Syntax-check with the real core when available. Neither branch starts
	// a proxy or connects to the synthetic endpoints.
	xray, err := exec.LookPath("xray")
	if err != nil {
		xray = "/bin/true"
	}
	if err := os.Symlink(xray, filepath.Join(dir, "xray")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPinSelectsVerifiedChannelOnce(t *testing.T) {
	dir := staging(t)
	calls := 0
	probe := func(_ context.Context, rs []server.Server, opts tester.Options) []tester.Result {
		calls++
		for _, s := range rs {
			if len(s.XHTTPAlternates) != 0 || s.Name != "chosen" || opts.SOMark != 0 {
				t.Fatal("probe accidentally used another profile, mark or balancer")
			}
		}
		if calls == 1 {
			if len(rs) != 3 {
				t.Fatal("did not test all three paths")
			}
			return []tester.Result{
				{Server: rs[0], Alive: false},
				{Server: rs[1], Alive: true, Latency: 2 * time.Second},
				{Server: rs[2], Alive: true, Latency: time.Second},
			}
		}
		if len(rs) != 1 || opts.TestURL != "https://www.cloudflare.com/cdn-cgi/trace" {
			t.Fatal("expected a separate second probe")
		}
		// The fastest path failed the second check. Only the slower one works.
		return []tester.Result{{Server: rs[0], Alive: rs[0].Address == "8.8.8.8"}}
	}
	if err := pin(t.Context(), dir, probe); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "xray.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("insecure file mode")
	}
	var cfg struct {
		Inbounds                      []xrayconfig.Inbound
		Outbounds                     []xrayconfig.Outbound
		Observatory, BurstObservatory json.RawMessage
		Routing                       xrayconfig.Routing
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Inbounds) != 1 || cfg.Inbounds[0].Listen != "127.0.0.1" || cfg.Inbounds[0].Port != 1080 || cfg.Inbounds[0].Protocol != "socks" ||
		len(cfg.Outbounds) != 1 || cfg.Outbounds[0].Protocol != "vless" || cfg.Outbounds[0].StreamSettings == nil ||
		cfg.Outbounds[0].StreamSettings.Sockopt != nil ||
		cfg.Observatory != nil || cfg.BurstObservatory != nil || len(cfg.Routing.Balancers) != 0 || len(cfg.Routing.Rules) != 0 {
		t.Fatal("unexpected listener, mark or fallback route")
	}
	var socks struct{ UDP bool }
	if err := json.Unmarshal(cfg.Inbounds[0].Settings, &socks); err != nil || !socks.UDP {
		t.Fatal("SOCKS must accept UDP")
	}
	if tls := cfg.Outbounds[0].StreamSettings.TLSSettings; tls == nil || tls.ServerName != "sni.example" || tls.AllowInsecure {
		t.Fatal("TLS identity changed")
	}
	var selected struct {
		Address string
		Port    int
	}
	if err := json.Unmarshal(cfg.Outbounds[0].Settings, &selected); err != nil || selected.Address != "8.8.8.8" || selected.Port != 443 {
		t.Fatal("wrong endpoint pinned")
	}
	if err := pin(t.Context(), dir, probe); err == nil || calls != 3 {
		t.Fatal("a second run must not re-test or replace the pinned path")
	}
}

func TestPinDoesNotInstallBrokenRoute(t *testing.T) {
	dir := staging(t)
	probe := func(_ context.Context, rs []server.Server, _ tester.Options) []tester.Result {
		return make([]tester.Result, len(rs))
	}
	if err := pin(t.Context(), dir, probe); err == nil {
		t.Fatal("no working channel")
	}
	if _, err := os.Stat(filepath.Join(dir, "xray.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("wrote an unverified config")
	}
}
