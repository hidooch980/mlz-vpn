package resilience

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func testNodes() []model.Node {
	return []model.Node{
		{ID: "hy2", Protocol: "hysteria2", Address: "h.example.com", Port: 443, Params: map[string]string{"password": "p"}},
		{ID: "tuic", Protocol: "tuic", Address: "t.example.com", Port: 443, Params: map[string]string{}},
		{ID: "trojan", Protocol: "trojan", Address: "tr.example.com", Port: 443, Params: map[string]string{"password": "p"}},
		cdnNode("cdn"),
		{ID: "cdn-clean", Protocol: "vless", Address: "104.16.0.9", Port: 443, Tags: []string{TagCleanIP, TagCDN}, Params: map[string]string{"security": "tls", "type": "ws"}},
		{ID: "reality", Protocol: "vless", Address: "5.6.7.8", Port: 443, Params: map[string]string{"security": "reality"}},
		{ID: "ss", Protocol: "shadowsocks", Address: "s.example.com", Port: 8388, Params: map[string]string{}},
		{ID: "tor", Engine: model.CoreLyrebird, Protocol: "snowflake"},
		{ID: "dns", Engine: model.CoreDNSTT, Protocol: "dnstt"},
	}
}

func ids(ns []model.Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.ID
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestOrderForMode(t *testing.T) {
	cases := []struct {
		r    Result
		want []string
	}{
		{Result{Mode: ModeOpen}, []string{"reality", "hy2", "tuic", "cdn-clean", "cdn", "trojan", "ss", "tor", "dns"}},
		{Result{Mode: ModeUDPBlocked, UDPBlocked: true}, []string{"reality", "cdn-clean", "cdn", "trojan", "ss", "tor", "hy2", "tuic", "dns"}},
		{Result{Mode: ModeHeavyDPI}, []string{"reality", "cdn-clean", "cdn", "trojan", "hy2", "tuic", "ss", "tor", "dns"}},
		{Result{Mode: ModeHeavyDPI, UDPBlocked: true}, []string{"reality", "cdn-clean", "cdn", "trojan", "ss", "tor", "hy2", "tuic", "dns"}},
		{Result{Mode: ModeWhitelist}, []string{"cdn-clean", "cdn", "tor", "dns"}},
		{Result{Mode: ModeIntranet}, []string{"dns"}},
	}
	for _, c := range cases {
		got := ids(OrderNodes(testNodes(), c.r))
		if !eq(got, c.want) {
			t.Errorf("%s udp=%v: got %v want %v", c.r.Mode, c.r.UDPBlocked, got, c.want)
		}
	}
}

func TestOrderForModeKeepsIncomingRankWithinClass(t *testing.T) {
	// The incoming order is the Real Delay / Prioritize ranking: preserved per class.
	in := []model.Node{cdnNode("cdn-fast"), {ID: "reality-slow", Protocol: "vless", Params: map[string]string{"security": "reality"}},
		cdnNode("cdn-slow"), {ID: "reality-fast", Protocol: "vless", Params: map[string]string{"security": "reality"}}}
	got := ids(OrderNodes(in, Result{Mode: ModeHeavyDPI}))
	want := []string{"reality-slow", "reality-fast", "cdn-fast", "cdn-slow"}
	if !eq(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestWhitelistWithoutCDNNodesFallsBackToFullList(t *testing.T) {
	in := []model.Node{{ID: "reality", Protocol: "vless", Params: map[string]string{"security": "reality"}},
		{ID: "hy2", Protocol: "hysteria2"}}
	if got := OrderNodes(in, Result{Mode: ModeWhitelist}); len(got) != 2 {
		t.Fatalf("must not strand the user with zero candidates: %v", ids(got))
	}
}

func TestClassOfCDNHeuristics(t *testing.T) {
	if ClassOf(model.Node{Protocol: "vless", Address: "8.8.8.8", Params: map[string]string{"security": "tls", "type": "ws"}}) != ClassTLS {
		t.Fatal("non-Cloudflare IP literal is not CDN-fronted")
	}
	if ClassOf(model.Node{Protocol: "vless", Address: "104.16.1.1", Params: map[string]string{"security": "tls", "type": "grpc"}}) != ClassCDN {
		t.Fatal("Cloudflare IP with grpc+tls is CDN-fronted")
	}
	if ClassOf(model.Node{Protocol: "vless", Address: "x.com", Params: map[string]string{"security": "tls", "type": "xhttp"}}) != ClassCDN {
		t.Fatal("xhttp+tls on a domain is CDN-fronted")
	}
	if ClassOf(model.Node{Protocol: "vless", Address: "x.com", Params: map[string]string{"type": "ws"}}) != ClassPlain {
		t.Fatal("ws without tls cannot be fronted on 443")
	}
}
