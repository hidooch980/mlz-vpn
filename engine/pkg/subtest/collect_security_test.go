package subtest

import (
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Entry hosts registered under Iran's NIC are administratively reachable by
// the same party the tunnel is meant to bypass. Raw IPs and foreign names
// must still pass: only the registry is in question, not the location.
func TestIREntryDomainFilter(t *testing.T) {
	cases := map[string]bool{
		"vless://" + uuid + "@leviko-de6079.shopingggg.ir:443?security=reality&pbk=k&sni=x": true,
		"trojan://pw@sub.example.co.ir:443?sni=x":                                           true,
		"trojan://pw@EXAMPLE.IR:443?sni=x":                                                  true,
		"trojan://pw@example.ir.example.com:443?sni=x":                                      false,
		"trojan://pw@example.com:443?sni=x":                                                 false,
		"hysteria2://pw@203.0.113.9:443?sni=x":                                              false,
	}
	for raw, want := range cases {
		if got := IsIREntryDomain(mustParse(t, raw)); got != want {
			t.Errorf("IsIREntryDomain(%q) = %v, want %v", raw, got, want)
		}
	}
}

// A WS or TCP transport without TLS carries the proxy handshake in clear
// text. Shadowsocks, Hysteria2 and TUIC encrypt at the protocol layer and
// must not be caught by this rule.
func TestNoTLSFilter(t *testing.T) {
	cases := map[string]bool{
		"vless://" + uuid + "@a.example.com:80?type=ws&host=cdn.example":          true,
		"vless://" + uuid + "@a.example.com:80?security=none&type=ws":             true,
		"vless://" + uuid + "@a.example.com:80?type=grpc&serviceName=s":           true,
		"vless://" + uuid + "@a.example.com:443?security=tls&type=ws&host=cdn.ex": false,
		"vless://" + uuid + "@a.example.com:443?security=reality&pbk=k&type=tcp":  false,
		"hysteria2://pw@a.example.com:443?sni=a":                                  false,
		"ss://YWVzLTI1Ni1nY206cHc@1.2.3.4:8388":                                   false,
		"tuic://" + uuid + ":pw@a.example.com:443?congestion_control=bbr&sni=a":   false,
		"vless://" + uuid + "@a.example.com:443?security=tls&type=xhttp&path=/x":  false,
	}
	for raw, want := range cases {
		if got := HasNoTLS(mustParse(t, raw)); got != want {
			t.Errorf("HasNoTLS(%q) = %v, want %v", raw, got, want)
		}
	}
}

// One UUID spread over many hosts means one operator sees that share of all
// user traffic. MaxPerExitIP cannot catch it when the operator fronts several
// exit addresses, so the credential itself is capped.
func TestIdentityKeyAndCap(t *testing.T) {
	shared := "e894c08a-2222-3333-4444-555555555555"
	var nodes []model.Node
	for i, host := range []string{"nl1.example.com", "nl2.example.com", "nl6.example.com", "fi5.example.com", "fi6.example.com"} {
		n := mustParse(t, "vless://"+shared+"@"+host+":443?security=tls&type=ws&host=cdn.example&path=/x")
		n.Port = 2000 + i
		nodes = append(nodes, n)
	}
	// An unrelated operator must not be affected by the cap above.
	nodes = append(nodes, mustParse(t, "vless://"+uuid+"@other.example.com:443?security=tls&type=ws&host=cdn.example"))

	kept, st := Prepare(nodes, 0)
	if st.SameIdent != 3 || len(kept) != 3 {
		t.Fatalf("identity cap: kept %d nodes, dropped %d (want 3 kept, 3 dropped)", len(kept), st.SameIdent)
	}
}

// Two hosts of the same operator can carry different UUIDs while sharing one
// Reality public key, which is derived from the server's private key. Keying
// only on the UUID would let that operator fill the list.
func TestIdentityKeyPrefersRealityPublicKey(t *testing.T) {
	a := mustParse(t, "vless://"+uuid+"@a.example.com:443?security=reality&pbk=SharedPbk_123&sid=ab&sni=www.apple.com")
	b := mustParse(t, "vless://22222222-2222-2222-2222-222222222222@b.example.com:443?security=reality&pbk=SharedPbk_123&sid=cd&sni=www.apple.com")
	if ka, kb := IdentityKey(a), IdentityKey(b); ka != kb || ka != "pbk:SharedPbk_123" {
		t.Fatalf("reality hosts must share an identity: %q vs %q", ka, kb)
	}
	// Without a pbk the UUID is the identity, case-insensitively.
	c := mustParse(t, "vless://"+strings.ToUpper(uuid)+"@c.example.com:443?security=tls&type=ws&host=cdn.ex")
	if got := IdentityKey(c); got != "uuid:"+uuid {
		t.Fatalf("IdentityKey fallback = %q", got)
	}
	// A node with no recognisable credential is never capped.
	if got := IdentityKey(model.Node{Protocol: "shadowsocks", Address: "s.example", Port: 443}); got != "" {
		t.Fatalf("unknown identity = %q, want empty", got)
	}
}

// Collectors strip channel names from the display name but leave them inside
// query values, where they are sent in every TLS handshake the client makes.
func TestCleanAdParams(t *testing.T) {
	n := mustParse(t, "vless://"+uuid+"@de3.example.com:443?security=tls&type=ws&host=cdn.example&path=/?Telegram---PLANB_NET")
	out := CleanAdParams(n)
	if out.Params["path"] != "/" {
		t.Errorf("path = %q, want the functional prefix only", out.Params["path"])
	}
	if out.Params["host"] != "cdn.example" {
		t.Errorf("clean host must survive: %q", out.Params["host"])
	}
	// Credentials may legitimately contain "@" and must never be rewritten.
	tr := mustParse(t, "trojan://p@ssw0rd@a.example.com:443?sni=a.example.com")
	if got := CleanAdParams(tr).Params["password"]; got != "p@ssw0rd" {
		t.Errorf("password rewritten to %q", got)
	}
	re := mustParse(t, "vless://"+uuid+"@a.example.com:443?security=reality&pbk=AbC-xYz_123&sid=Ab12&sni=www.apple.com")
	if got := CleanAdParams(re).Params["pbk"]; got != "AbC-xYz_123" {
		t.Errorf("pbk rewritten to %q", got)
	}
}

// Prepare must report each drop reason separately so the workflow summary can
// show why a pool shrank, instead of silently publishing a thin feed.
func TestPrepareCountsEveryDropReason(t *testing.T) {
	nodes := []model.Node{
		mustParse(t, "trojan://pw@ok.example.com:443?sni=ok.example.com"),
		mustParse(t, "trojan://pw@bad.ir:443?sni=bad"),
		mustParse(t, "vless://"+uuid+"@clear.example.com:80?type=ws&host=cdn.ex"),
		mustParse(t, "hysteria2://pw@insecure.example.com:443?insecure=1&sni=a"),
		model.Node{Protocol: "openvpn", Address: "ov.example.com", Port: 1194}, // unsupported since wave 1.2.0 added wireguard
	}
	kept, st := Prepare(nodes, 0)
	if st.IRDomain != 1 || st.NoTLS != 1 || st.Insecure != 1 {
		t.Fatalf("drop counters = ir:%d notls:%d insecure:%d", st.IRDomain, st.NoTLS, st.Insecure)
	}
	if len(kept) != 1 || st.Candidates != 1 {
		t.Fatalf("kept %d nodes, want 1", len(kept))
	}
}
