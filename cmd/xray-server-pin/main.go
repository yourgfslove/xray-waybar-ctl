// Command xray-server-pin runs once, before the server firewall is armed.
// The runtime gets only the winning Xray config, never the subscription.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yourgfslove/xray-waybar-ctl/internal/process"
	"github.com/yourgfslove/xray-waybar-ctl/internal/server"
	"github.com/yourgfslove/xray-waybar-ctl/internal/store"
	"github.com/yourgfslove/xray-waybar-ctl/internal/tester"
	"github.com/yourgfslove/xray-waybar-ctl/internal/xrayconfig"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: xray-server-pin <staging-directory>")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := pin(ctx, os.Args[1], tester.Test); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type probeFunc func(context.Context, []server.Server, tester.Options) []tester.Result

func pin(ctx context.Context, dir string, probe probeFunc) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	output := filepath.Join(dir, "xray.json")
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return errors.New("Канал уже закреплён. Конфигурация сохранена без изменений.")
	}
	cache, err := store.LoadCache(filepath.Join(dir, "servers.json"))
	if err != nil {
		return err
	}
	name, err := os.ReadFile(filepath.Join(dir, "selected"))
	if err != nil {
		return err
	}
	selected := strings.TrimSuffix(string(name), "\n")
	var routes []server.Server
	for _, s := range cache.Servers {
		if s.Name == selected {
			routes = candidates(ctx, s, net.DefaultResolver.LookupNetIP)
			if len(routes) > 0 {
				break
			}
		}
	}
	if len(routes) == 0 {
		return errors.New("Нет подходящего канала VLESS с TLS или REALITY и внешним IPv4.")
	}

	bin := filepath.Join(dir, "xray")
	opts := tester.Options{
		XrayBin: bin, TestURL: "https://www.gstatic.com/generate_204",
		Timeout: 7 * time.Second, Concurrency: min(3, len(routes)),
	}
	fmt.Printf("Проверяю каналы по отдельности · %d\n", len(routes))
	opts.StartPort, err = probePorts(opts.Concurrency)
	if err != nil {
		return err
	}
	results := probe(ctx, routes, opts)
	tester.SortByLatency(results)
	for _, r := range results {
		if !r.Alive {
			break
		}
		// Check a second destination before committing to a single path.
		opts.TestURL = "https://www.cloudflare.com/cdn-cgi/trace"
		if !probe(ctx, []server.Server{r.Server}, opts)[0].Alive {
			continue
		}
		raw, err := xrayconfig.Generate(r.Server, xrayconfig.Options{SocksPort: 1080, ProxyOnly: true})
		if err != nil {
			return err
		}
		if err := process.CheckConfig(ctx, bin, raw, nil); err != nil {
			return err
		}
		f, err := os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, writeErr := f.Write(raw)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			_ = os.Remove(output)
			return err
		}
		fmt.Printf("Закреплён один канал · %s/%s · %d мс\n", r.Server.Network, r.Server.Security, r.Latency.Milliseconds())
		return nil
	}
	return errors.New("Проверку HTTPS не прошёл ни один канал. Сеть не изменена.")
}

// tester uses consecutive ports. Avoid probing an unrelated SOCKS listener
// if the corresponding temporary Xray cannot bind its own socket.
func probePorts(count int) (int, error) {
	addr := net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	for range 8 {
		addr.Port = 0
		base, err := net.ListenTCP("tcp4", &addr)
		if err != nil {
			return 0, err
		}
		start := base.Addr().(*net.TCPAddr).Port
		_ = base.Close()
		for i := 1; i < count; i++ {
			addr.Port = start + i
			var ln *net.TCPListener
			ln, err = net.ListenTCP("tcp4", &addr)
			if err != nil {
				break
			}
			_ = ln.Close()
		}
		if err == nil {
			return start, nil
		}
	}
	return 0, errors.New("Нет свободных портов для проверки каналов.")
}

type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

func candidates(ctx context.Context, primary server.Server, lookup lookupFunc) []server.Server {
	var out []server.Server
	for _, s := range append([]server.Server{primary}, primary.XHTTPAlternates...) {
		if s.Protocol != "vless" || s.UUID == "" || s.UUID != primary.UUID || s.AllowInsecure || s.Address == "" ||
			(s.Security != "tls" && s.Security != "reality") || s.Port < 1 || s.Port > 65535 || !singleTransport(s) {
			continue
		}
		// Resolve once, before the kill switch. Preserve the domain used for
		// authentication and HTTP routing when pinning a numeric dial address.
		s.XHTTPAlternates = nil
		s.Raw = ""
		if _, err := netip.ParseAddr(s.Address); err != nil && s.SNI == "" {
			s.SNI = s.Address
		}
		dnsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ips, err := lookup(dnsCtx, "ip4", s.Address)
		cancel()
		if err != nil {
			continue
		}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !publicIPv4(ip) {
				continue
			}
			s.Address = ip.String()
			out = append(out, s)
			break
		}
	}
	return out
}

// Exclude local, shared, reserved and test ranges before starting probes.
// The server firewall independently validates the final IPv4 literal.
func publicIPv4(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	first := ip.As4()[0]
	if first == 0 || first >= 240 {
		return false
	}
	for _, block := range []string{"100.64.0.0/10", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

func singleTransport(s server.Server) bool {
	if s.Network != "xhttp" && s.Network != "tcp" {
		return false
	}
	for name := range s.XHTTPExtra {
		switch strings.ToLower(name) {
		case "downloadsettings", "sockopt", "dialerproxy":
			return false
		}
	}
	return true
}
