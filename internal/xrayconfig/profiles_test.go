package xrayconfig

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/yourgfslove/xray-waybar-ctl/internal/process"
	"github.com/yourgfslove/xray-waybar-ctl/internal/routing"
	"github.com/yourgfslove/xray-waybar-ctl/internal/server"
)

const profile = `{
	"dns":{"servers":["ignored.example"]},
	"routing":{"rules":[{"outboundTag":"direct"}]},
	"inbounds":[{"port":1234}],
	"outbounds":[
		{"protocol":"vless","tag":"proxy",
		 "settings":{"id":"00000000-0000-0000-0000-000000000001","address":"primary.example","port":443},
		 "streamSettings":{"network":"xhttp","security":"reality","xhttpSettings":{"path":"/x"},
		 "realitySettings":{"serverName":"example.org","publicKey":"J_c2B4hmAaiRlwyCjrJgU7DntDiBmULe1FrMbN1uNE0"}}},
		{"protocol":"vless","tag":"a",
		 "settings":{"vnext":[{"address":"backup.example","port":443,"users":[{"id":"00000000-0000-0000-0000-000000000001"}]}]},
		 "streamSettings":{"network":"xhttp","security":"tls","tlsSettings":{"serverName":"backup.example","allowInsecure":false},
		 "xhttpSettings":{"mode":"packet-up","path":"/b","extra":{"seqPlacement":"query"}}}},
		{"tag":"other","protocol":"freedom"}
	]
}`

func testPrimary() server.Server {
	return server.Server{
		Protocol: "vless", Network: "xhttp", Security: "reality", Address: "primary.example", Port: 443,
		UUID: "00000000-0000-0000-0000-000000000001", SNI: "example.org", Path: "/x",
		PublicKey: "J_c2B4hmAaiRlwyCjrJgU7DntDiBmULe1FrMbN1uNE0",
	}
}

func TestProfileFailover(t *testing.T) {
	servers := []server.Server{testPrimary(), testPrimary()}
	servers[1].UUID = "different-location"
	if n := AttachXHTTP(servers, []byte("["+profile+"]"), nil); n != 1 || len(servers[1].XHTTPAlternates) != 0 {
		t.Fatal("profile identity mismatch")
	}
	alt := servers[0].XHTTPAlternates[0]
	if alt.Address != "backup.example" || string(alt.XHTTPExtra["seqPlacement"]) != `"query"` {
		t.Fatal("lost TLS backup options")
	}
	opts := Options{SocksPort: 1080, SOMark: 666, Rules: &routing.Rules{
		BlockDomains: []string{"domain:blocked.example"}, ProxyDomains: []string{"domain:proxy.example"},
		DirectDomains: []string{"domain:direct.example"},
	}}
	raw, err := Generate(servers[0], opts)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Inbounds    []Inbound
		Outbounds   []Outbound
		Observatory *Observatory
		Routing     Routing
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Inbounds) != 1 || c.Inbounds[0].Port != 1080 || strings.Contains(string(raw), "ignored.example") || len(c.Outbounds) != 4 {
		t.Fatal("unexpected remote config imported")
	}
	for _, out := range c.Outbounds {
		if out.StreamSettings.Sockopt.Mark != 666 {
			t.Fatal("unmarked route", out.Tag)
		}
	}
	if c.Observatory == nil || !c.Observatory.EnableConcurrency || len(c.Routing.Balancers) != 1 ||
		c.Routing.Balancers[0].FallbackTag != "proxy-2" || c.Routing.Balancers[0].Strategy["type"] != "leastPing" {
		t.Fatal("invalid observation or fallback policy")
	}
	r := c.Routing.Rules
	if len(r) != 4 || r[0].OutboundTag != "block" || r[1].BalancerTag != "xhttp" || r[1].OutboundTag != "" ||
		r[2].OutboundTag != "direct" || r[3].BalancerTag != "xhttp" || r[3].InboundTag[0] != "socks-in" {
		t.Fatal("incorrect routing order", r)
	}
	if xray, err := exec.LookPath("xray"); err == nil {
		if err := process.CheckConfig(t.Context(), xray, raw, nil); err != nil {
			t.Fatal(err)
		}
	}
	opts.ForceAllDirect = true
	raw, err = Generate(servers[0], opts)
	if err != nil || strings.Contains(string(raw), "balancer") || strings.Contains(string(raw), "backup.example") {
		t.Fatal("direct mode should not probe alternate routes")
	}
	current := []server.Server{testPrimary()}
	if AttachXHTTP(current, nil, servers) != 1 {
		t.Fatal("failed to reuse cached routes during outage")
	}
	current[0].PublicKey = "rotated"
	if AttachXHTTP(current, nil, servers) != 0 || len(current[0].XHTTPAlternates) > 0 {
		t.Fatal("reused routes after key rotation")
	}
}

func TestRejectUnsafeOrAmbiguousProfiles(t *testing.T) {
	for name, invalid := range map[string]string{
		"ambiguous":     profile + "," + profile,
		"other account": strings.Replace(profile, `"users":[{"id":"0`, `"users":[{"id":"1`, 1),
		"insecure":      strings.Replace(profile, "false", "true", 1),
		"nested":        strings.Replace(profile, `"seqPlacement":"query"`, `"downloadSettings":{"address":"other.example"}`, 1),
		"mark":          strings.Replace(profile, `"security":"tls"`, `"security":"tls","sockopt":{"mark":1}`, 1),
		"loopback":      strings.ReplaceAll(profile, "backup.example", "127.0.0.1"),
		"wrong path":    strings.Replace(profile, "/x", "/other", 1),
	} {
		t.Run(name, func(t *testing.T) {
			servers := []server.Server{testPrimary()}
			if AttachXHTTP(servers, []byte("["+invalid+"]"), nil) != 0 || len(servers[0].XHTTPAlternates) > 0 {
				t.Fatal("accepted unsafe or unrelated profile")
			}
		})
	}
}
