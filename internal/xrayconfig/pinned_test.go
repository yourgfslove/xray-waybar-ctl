package xrayconfig

import (
	"testing"

	"github.com/yourgfslove/xray-waybar-ctl/internal/routing"
	"github.com/yourgfslove/xray-waybar-ctl/internal/server"
)

func TestProxyOnlyRejectsAlternateRoutes(t *testing.T) {
	s := server.Server{
		Protocol: "vless", UUID: "00000000-0000-0000-0000-000000000001",
		Address: "1.1.1.1", Port: 443, Network: "xhttp", Security: "tls", SNI: "cdn.example",
	}
	opts := Options{SocksPort: 1080, ProxyOnly: true}
	if _, err := Generate(s, opts); err != nil {
		t.Fatal(err)
	}
	direct, split, balanced := opts, opts, s
	direct.ForceAllDirect = true
	split.Rules = &routing.Rules{}
	balanced.XHTTPAlternates = []server.Server{s}
	for _, test := range []struct {
		name    string
		server  server.Server
		options Options
	}{
		{"direct", s, direct},
		{"rules", s, split},
		{"alternates", balanced, opts},
	} {
		if _, err := Generate(test.server, test.options); err == nil {
			t.Errorf("ProxyOnly accepted %s", test.name)
		}
	}
}
