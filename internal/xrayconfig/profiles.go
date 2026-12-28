package xrayconfig

import (
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/yourgfslove/xray-waybar-ctl/internal/server"
)

// Different locations can share the same host, port, path and REALITY key.
// Always bind extra routes to the specific account in the URI subscription.
type profileKey struct {
	id, address, path, host, security, sni, publicKey, shortID string
	port                                                       int
}

func key(s server.Server) profileKey {
	return profileKey{s.UUID, s.Address, defaultStr(s.Path, "/"), s.Host, s.Security, s.SNI, s.PublicKey, s.ShortID, s.Port}
}

// AttachXHTTP augments matching links in place. previous must come from the
// same subscription and is used only when the optional JSON feed is down.
// Never adopt remote inbounds, routing, DNS, probe URLs or socket options.
func AttachXHTTP(servers []server.Server, body []byte, previous []server.Server) int {
	var profiles []struct{ Outbounds []json.RawMessage }
	groups := make(map[profileKey][]server.Server)
	if json.Unmarshal(body, &profiles) == nil && len(profiles) > 0 {
		for _, profile := range profiles {
			primary, routes := xhttpGroup(profile.Outbounds)
			if primary.UUID == "" {
				continue
			}
			k := key(primary)
			if _, duplicate := groups[k]; duplicate {
				routes = nil
			}
			groups[k] = routes
		}
	} else {
		for _, s := range previous {
			if len(s.XHTTPAlternates) > 0 {
				groups[key(s)] = s.XHTTPAlternates
			}
		}
	}
	count := 0
	for i, s := range servers {
		if s.Protocol == "vless" && s.Network == "xhttp" {
			servers[i].XHTTPAlternates = groups[key(s)]
			if len(servers[i].XHTTPAlternates) > 0 {
				count++
			}
		}
	}
	return count
}

func xhttpGroup(raw []json.RawMessage) (server.Server, []server.Server) {
	// Remnawave profiles use proxy for the primary, proxy-N for additional
	// paths and a for the TLS backup. Bound the number of background probes.
	routes := make(map[string]server.Server)
	for _, entry := range raw {
		var o Outbound
		if json.Unmarshal(entry, &o) != nil {
			continue
		}
		switch o.Tag {
		case "proxy", "proxy-2", "proxy-3", "proxy-4", "a":
		default:
			continue
		}
		if _, duplicate := routes[o.Tag]; duplicate {
			return server.Server{}, nil
		}
		if s, ok := xhttpRoute(o); ok {
			routes[o.Tag] = s
		}
	}
	primary := routes["proxy"]
	var extra []server.Server
	for _, tag := range []string{"proxy-2", "proxy-3", "proxy-4", "a"} {
		if s, ok := routes[tag]; ok && s.UUID == primary.UUID {
			extra = append(extra, s)
		}
	}
	return primary, extra
}

func xhttpRoute(o Outbound) (server.Server, bool) {
	st := o.StreamSettings
	if o.Protocol != "vless" || st == nil || st.Network != "xhttp" || st.XHTTPSettings == nil || st.Sockopt != nil {
		return server.Server{}, false
	}
	var v struct {
		vlessSettings
		Vnext []struct {
			Address string
			Port    int
			Users   []vlessSettings
		}
	}
	if json.Unmarshal(o.Settings, &v) != nil {
		return server.Server{}, false
	}
	if v.Vnext != nil {
		if len(v.Vnext) != 1 || len(v.Vnext[0].Users) != 1 || v.ID != "" {
			return server.Server{}, false
		}
		v.vlessSettings = v.Vnext[0].Users[0]
		v.Address, v.Port = v.Vnext[0].Address, v.Vnext[0].Port
	}
	if v.ID == "" || v.Address == "" || v.Port < 1 || v.Port > 65535 ||
		v.Flow != "" || defaultStr(v.Encryption, "none") != "none" {
		return server.Server{}, false
	}
	if ip, err := netip.ParseAddr(v.Address); err == nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return server.Server{}, false
		}
	} else if strings.ContainsAny(v.Address, "/:@ \t\r\n") || !strings.Contains(v.Address, ".") {
		return server.Server{}, false
	}
	x := st.XHTTPSettings
	switch x.Mode {
	case "", "auto", "stream-up", "stream-one", "packet-up":
	default:
		return server.Server{}, false
	}
	// Allow only simple placement options in an auxiliary profile. Richer
	// options (such as downloadSettings) remain available via explicit URIs.
	for name, value := range x.Extra {
		switch name {
		case "mode", "seqPlacement", "sessionPlacement", "sessionIDPlacement", "uplinkHTTPMethod", "uplinkDataPlacement":
			var str string
			if json.Unmarshal(value, &str) != nil || str == "" || len(str) > 32 {
				return server.Server{}, false
			}
		default:
			return server.Server{}, false
		}
	}
	s := server.Server{
		Protocol: "vless", UUID: v.ID, Address: v.Address, Port: v.Port, Encryption: "none",
		Network: "xhttp", Security: st.Security, Path: x.Path, Host: x.Host, XHTTPMode: x.Mode, XHTTPExtra: x.Extra,
	}
	switch {
	case st.Security == "reality" && o.Tag != "a" && st.RealitySettings != nil:
		r := st.RealitySettings
		if r.PublicKey == "" {
			return server.Server{}, false
		}
		s.SNI, s.Fingerprint, s.PublicKey, s.ShortID, s.SpiderX = r.ServerName, r.Fingerprint, r.PublicKey, r.ShortID, r.SpiderX
	case st.Security == "tls" && o.Tag == "a" && st.TLSSettings != nil && !st.TLSSettings.AllowInsecure:
		t := st.TLSSettings
		s.SNI, s.Fingerprint, s.ALPN, s.EnableSessionResumption = t.ServerName, t.Fingerprint, t.ALPN, t.EnableSessionResumption
	default:
		return server.Server{}, false
	}
	return s, s.SNI != ""
}
