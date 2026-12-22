package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

// Wave 2.5.0: candidate failures are classified and summarized in Persian.
func TestClassifyConnectError(t *testing.T) {
	cases := []struct {
		stage string
		err   string
		want  connectFailureCategory
	}{
		{"verify", "server failed end-to-end health check: context deadline exceeded", failTimeout},
		{"verify", "tls: failed to verify certificate: x509: expired", failTLS},
		{"start", "libbox: create service: invalid config", failCoreStart},
		{"verify", "dial tcp: lookup de.example.com: no such host", failDNS},
		{"verify", "dial tcp 1.2.3.4:443: connect: connection refused", failRefused},
		{"verify", "server failed end-to-end health check: status 403", failHealth},
	}
	for _, c := range cases {
		if got := classifyConnectError(c.stage, errors.New(c.err)); got != c.want {
			t.Errorf("classify(%s, %q) = %s, want %s", c.stage, c.err, got, c.want)
		}
	}
	summary := connectFailureSummaryFA(map[connectFailureCategory]int{
		failTimeout: 9, failTLS: 3, failCoreStart: 1,
	})
	for _, want := range []string{"تایم‌اوت", "9", "TLS", "شروع‌نشدن هسته"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary %q missing %q", summary, want)
		}
	}
	if connectFailureSummaryFA(nil) != "" {
		t.Error("empty failures must summarize to empty")
	}
}

// Known libbox shapes map to precise Persian; unknown shapes stay empty so
// no raw English dump reaches the user.
func TestPersianCoreErrorFA(t *testing.T) {
	if got := persianCoreErrorFA(errors.New("listen tcp: bind: address already in use")); !strings.Contains(got, "پورت") {
		t.Errorf("address-in-use mapping = %q", got)
	}
	if got := persianCoreErrorFA(errors.New("x509: certificate signed by unknown authority")); !strings.Contains(got, "گواهی") {
		t.Errorf("x509 mapping = %q", got)
	}
	if got := persianCoreErrorFA(errors.New("some novel libbox failure")); got != "" {
		t.Errorf("unknown error must not leak raw, got %q", got)
	}
}

// Wave 2.5.0: the shortlist is protocol-diverse — a working family at
// rank 9+ is tried before the ninth near-identical Reality node.
func TestShortlistDiverseFamiliesFirst(t *testing.T) {
	var ranked []probe.ProbeResult
	for i := 0; i < 12; i++ {
		ranked = append(ranked, probe.ProbeResult{Node: model.Node{
			Protocol: "vless", Address: fmt.Sprintf("r%d.example.com", i), Port: 443,
			Params: map[string]string{"security": "reality"},
		}})
	}
	ranked = append(ranked,
		probe.ProbeResult{Node: model.Node{Protocol: "hysteria2", Address: "h.example.com", Port: 443}},
		probe.ProbeResult{Node: model.Node{Protocol: "trojan", Address: "t.example.com", Port: 443}},
	)
	attempts := shortlistConnectionAttempts(ranked, 8)
	families := map[string]bool{}
	for _, a := range attempts {
		families[probe.ProtocolFamily(a.Node)] = true
	}
	if !families["hysteria2"] || !families["trojan"] || !families["reality"] {
		t.Fatalf("shortlist not diverse: %v", families)
	}
	if attempts[1].Node.Protocol != "hysteria2" {
		t.Fatalf("diverse families must come early, second = %s", attempts[1].Node.Protocol)
	}
}

func TestAttemptVerifyTimeoutShrinksWithBudget(t *testing.T) {
	if got := attemptVerifyTimeout(context.Background(), 4); got != 6*time.Second {
		t.Fatalf("no deadline = %v, want 6s", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	if got := attemptVerifyTimeout(ctx, 4); got < 3*time.Second || got > 4*time.Second {
		t.Fatalf("16s/4 attempts = %v, want ~4s", got)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel2()
	if got := attemptVerifyTimeout(ctx2, 8); got != 3*time.Second {
		t.Fatalf("floor = %v, want 3s", got)
	}
}

// Wave 2.5.0: UDP candidates the TCP-only Android ranking cannot measure
// get reserved attempt slots instead of being dropped.
func TestReserveUDPCandidates(t *testing.T) {
	var attempts []probe.ProbeResult
	var nodes []model.Node
	for i := 0; i < 16; i++ {
		n := model.Node{Protocol: "vless", Address: fmt.Sprintf("r%d.example.com", i), Port: 443,
			Params: map[string]string{"security": "reality"}}
		attempts = append(attempts, probe.ProbeResult{Node: n})
		nodes = append(nodes, n)
	}
	hy2 := model.Node{Protocol: "hysteria2", Address: "h.example.com", Port: 443}
	tuic := model.Node{Protocol: "tuic", Address: "u.example.com", Port: 443}
	nodes = append(nodes, hy2, tuic)
	out := reserveUDPCandidates(attempts, nodes, attempts, 16)
	if len(out) != 16 {
		t.Fatalf("limit broken: %d attempts", len(out))
	}
	udp := 0
	for _, a := range out {
		if probe.IsUDPProtocol(a.Node) {
			udp++
		}
	}
	if udp != 2 {
		t.Fatalf("UDP reserve = %d, want 2 (hy2+tuic)", udp)
	}
	if out[4].Node.Protocol != "hysteria2" {
		t.Fatalf("UDP must be tried early, position 4 = %s", out[4].Node.Protocol)
	}
}
