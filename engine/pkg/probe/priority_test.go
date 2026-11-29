package probe

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

var fixedNow = time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)

func res(id, region, proto string, delay int, params map[string]string) ProbeResult {
	n := model.Node{ID: id, Region: region, Protocol: proto, Engine: model.CoreSingBox, Address: id + ".example", Port: 443, Weight: 0.8, Params: params}
	if params["type"] == "xhttp" {
		n.Engine = model.CoreXray
	}
	return ProbeResult{Node: n, RealDelayMS: delay}
}

func ids(rs []ProbeResult) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Node.ID
	}
	return out
}

func TestPrioritizeIsDeterministicAcrossInputOrder(t *testing.T) {
	base := []ProbeResult{
		res("a", "DE", "shadowsocks", 120, nil),
		res("b", "NL", "shadowsocks", 120, nil),
		res("c", "FI", "vless", 90, map[string]string{"security": "reality"}),
		res("d", "TR", "hysteria2", 60, nil),
		res("e", "", "trojan", 200, nil),
		res("f", "AE", "vless", 80, map[string]string{"security": "tls", "allowInsecure": "1"}),
	}
	in := PriorityInput{Mode: model.EngineModeAuto, AutoCountry: true, Now: fixedNow}
	want := ids(Prioritize(base, in))
	perm := []int{5, 3, 1, 4, 0, 2}
	for round := 0; round < 6; round++ {
		shuffled := make([]ProbeResult, len(base))
		for i, p := range perm {
			shuffled[(i+round)%len(base)] = base[p]
		}
		if got := ids(Prioritize(shuffled, in)); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: order depends on input order: got %v want %v", round, got, want)
		}
	}
}

func TestPrioritizeDropsUnhealthyAndPutsInsecureLast(t *testing.T) {
	in := []ProbeResult{
		res("insecure-fast", "DE", "trojan", 20, map[string]string{"insecure": "1"}),
		res("slow-ok", "NL", "shadowsocks", 900, nil),
		{Node: model.Node{ID: "dead"}, Err: context.DeadlineExceeded},
	}
	got := ids(Prioritize(in, PriorityInput{Now: fixedNow}))
	if !reflect.DeepEqual(got, []string{"slow-ok", "insecure-fast"}) {
		t.Fatalf("got %v", got)
	}
}

func TestPrioritizeUDPProtocolsOnlyFirstWhenUDPWorks(t *testing.T) {
	in := []ProbeResult{
		res("hy2", "DE", "hysteria2", 40, nil),
		res("ss", "DE", "shadowsocks", 150, nil),
	}
	works := Prioritize(in, PriorityInput{Conditions: NetworkConditions{UDPKnown: true}, Now: fixedNow})
	if works[0].Node.ID != "hy2" {
		t.Fatalf("UDP works: expected hysteria2 first, got %v", ids(works))
	}
	blocked := Prioritize(in, PriorityInput{Conditions: NetworkConditions{UDPKnown: true, UDPBlocked: true}, Now: fixedNow})
	if blocked[0].Node.ID != "ss" {
		t.Fatalf("UDP blocked: expected TCP server first, got %v", ids(blocked))
	}
	if len(blocked) != 2 {
		t.Fatalf("UDP servers must stay as a last resort, got %v", ids(blocked))
	}
}

func TestPrioritizePrefersRealityAndXHTTPUnderSNIInterference(t *testing.T) {
	in := []ProbeResult{
		res("trojan-tls", "DE", "trojan", 70, nil),
		res("vless-tls", "DE", "vless", 70, map[string]string{"security": "tls"}),
		res("reality", "DE", "vless", 400, map[string]string{"security": "reality"}),
		res("xhttp", "DE", "vless", 400, map[string]string{"type": "xhttp", "security": "tls"}),
	}
	got := ids(Prioritize(in, PriorityInput{Conditions: NetworkConditions{SNIInterference: true}, Now: fixedNow}))
	if got[0] != "reality" || got[1] != "xhttp" {
		t.Fatalf("SNI interference: expected reality, xhttp first, got %v", got)
	}
	clean := ids(Prioritize(in, PriorityInput{Now: fixedNow}))
	if clean[0] == "reality" {
		t.Fatalf("without interference a much faster TLS server should win, got %v", clean)
	}
}

func TestPrioritizePenalizesRecentFailuresAndForgivesLater(t *testing.T) {
	h := NewHistory("")
	clock := fixedNow
	h.now = func() time.Time { return clock }
	a := res("flaky", "DE", "shadowsocks", 80, nil)
	b := res("steady", "DE", "shadowsocks", 100, nil)
	h.RecordConnect(a.Node, false, 0)
	h.RecordConnect(a.Node, false, 0)
	h.RecordConnect(b.Node, true, 100)

	got := ids(Prioritize([]ProbeResult{a, b}, PriorityInput{History: h, Now: fixedNow}))
	if got[0] != "steady" {
		t.Fatalf("recently failing server should rank below steady one, got %v", got)
	}
	if p := h.failurePenalty(a.Node, fixedNow.Add(4*time.Hour)); p > 0.001 {
		t.Fatalf("failure penalty should decay after hours, got %f", p)
	}
	for i := 0; i < 6; i++ {
		h.RecordConnect(a.Node, true, 80)
	}
	got = ids(Prioritize([]ProbeResult{a, b}, PriorityInput{History: h, Now: fixedNow}))
	if got[0] != "flaky" {
		t.Fatalf("server that recovered and is faster should win again, got %v", got)
	}
}

func TestPrioritizeAutoPrefersRegionsByMeasuredPing(t *testing.T) {
	// Identical servers in TR and DE; TR also has a much faster server, so in
	// Auto the TR copy should beat the DE copy. Nothing is hard-coded per country.
	in := []ProbeResult{
		res("de", "DE", "shadowsocks", 120, nil),
		res("tr", "TR", "shadowsocks", 120, nil),
		res("tr-fast", "TR", "shadowsocks", 30, nil),
	}
	got := ids(Prioritize(in, PriorityInput{AutoCountry: true, Now: fixedNow}))
	if !reflect.DeepEqual(got, []string{"tr-fast", "tr", "de"}) {
		t.Fatalf("got %v", got)
	}
}

func TestInferNetworkConditions(t *testing.T) {
	fail := func(r ProbeResult) ProbeResult { r.RealDelayMS = 0; r.Err = context.DeadlineExceeded; return r }
	all := []ProbeResult{
		fail(res("t1", "", "trojan", 0, nil)),
		fail(res("t2", "", "trojan", 0, nil)),
		fail(res("t3", "", "vless", 0, map[string]string{"security": "tls"})),
		res("r", "", "vless", 90, map[string]string{"security": "reality"}),
	}
	udp := false
	c := InferNetworkConditions(all, &udp)
	if !c.SNIInterference || !c.UDPKnown || !c.UDPBlocked {
		t.Fatalf("unexpected conditions %+v", c)
	}
	if c := InferNetworkConditions(all[:2], nil); c.SNIInterference || c.UDPKnown {
		t.Fatalf("too little evidence must stay neutral, got %+v", c)
	}
}

func TestHistoryPersistsAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.json")
	h := NewHistory(path)
	n := res("x", "DE", "shadowsocks", 50, nil).Node
	h.RecordConnect(n, false, 0)
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	again := NewHistory(path)
	s, ok := again.Stats(n)
	if !ok || s.ConsecutiveFailures != 1 || s.SuccessEWMA >= unknownSuccessPrior {
		t.Fatalf("history not restored: %+v ok=%v", s, ok)
	}
	var nilHistory *History
	nilHistory.RecordConnect(n, true, 1)
	if nilHistory.successRate(n) != unknownSuccessPrior {
		t.Fatal("nil history must be neutral")
	}
}

func TestSummarizeCountriesOrder(t *testing.T) {
	node := func(id, region string) model.Node {
		return model.Node{ID: id, Region: region, Protocol: "shadowsocks", Address: id, Port: 1}
	}
	nodes := []model.Node{
		node("u1", ""), node("u2", ""), node("u3", ""), node("u4", ""),
		node("us1", "US"), node("us2", "US"), node("us3", "US"),
		node("de1", "DE"), node("de2", "DE"),
		node("nl1", "NL"),
		node("tr1", "TR"),
		node("de1", "DE"), // duplicate endpoint
	}
	delays := map[string]int{
		NodeKey(node("nl1", "NL")): 45,
		NodeKey(node("de2", "DE")): 60,
		NodeKey(node("de1", "DE")): 0,
	}
	got := SummarizeCountries(nodes, delays)
	var codes []string
	for _, c := range got {
		codes = append(codes, c.Code)
	}
	if !reflect.DeepEqual(codes, []string{"NL", "DE", "US", "TR", UnknownCountryCode}) {
		t.Fatalf("got %v", codes)
	}
	de := got[1]
	if de.ServerCount != 2 || de.HealthyCount != 1 || de.BestPingMS != 60 || de.Flag != "🇩🇪" || de.NameFA != "آلمان" {
		t.Fatalf("bad DE row %+v", de)
	}
	if got[4].ServerCount != 4 {
		t.Fatalf("unknown group should hold 4 servers, got %+v", got[4])
	}
	if FlagEmoji("x") != "" || FlagEmoji("nl") != "🇳🇱" {
		t.Fatal("FlagEmoji mismatch")
	}
}

func TestProbeSuccessDoesNotClearConnectFailures(t *testing.T) {
	h := NewHistory("")
	n := res("x", "DE", "shadowsocks", 50, nil).Node
	h.RecordConnect(n, false, 0)
	h.RecordProbe(n, true, 50)
	if s, _ := h.Stats(n); s.ConsecutiveFailures != 1 {
		t.Fatalf("TCP-level probe success must not erase a real connection failure: %+v", s)
	}
	h.RecordConnect(n, true, 50)
	if s, _ := h.Stats(n); s.ConsecutiveFailures != 0 {
		t.Fatalf("successful connection should clear failures: %+v", s)
	}
}

func TestUnknownCountryFiltersFlaglessServers(t *testing.T) {
	nodes := []model.Node{{ID: "de", Region: "DE"}, {ID: "none"}}
	got := filterCandidates(nodes, model.EngineModeAuto, model.CountryPreference{Code: UnknownCountryCode})
	if len(got) != 1 || got[0].ID != "none" {
		t.Fatalf("got %+v", got)
	}
}
