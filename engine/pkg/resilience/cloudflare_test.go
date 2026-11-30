package resilience

import (
	"context"
	"errors"
	"math/rand"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestSampleCloudflareIPsStaysInRanges(t *testing.T) {
	ips := SampleCloudflareIPs(500, rand.New(rand.NewSource(1)))
	if len(ips) != 500 {
		t.Fatalf("got %d samples", len(ips))
	}
	seen := map[string]bool{}
	for _, s := range ips {
		ip := net.ParseIP(s)
		if ip == nil || !InCloudflareRanges(ip) {
			t.Fatalf("%s outside Cloudflare ranges", s)
		}
		if seen[s] {
			t.Fatalf("duplicate %s", s)
		}
		seen[s] = true
		if strings.HasSuffix(s, ".0") || strings.HasSuffix(s, ".255") {
			t.Fatalf("network/broadcast address sampled: %s", s)
		}
	}
	if InCloudflareRanges(net.ParseIP("8.8.8.8")) {
		t.Fatal("8.8.8.8 is not Cloudflare")
	}
}

func TestRankCleanIPs(t *testing.T) {
	got := RankCleanIPs([]CleanIP{
		{IP: "a", Successes: 1, Attempts: 2, LatencyMS: 50},
		{IP: "b", Successes: 2, Attempts: 2, LatencyMS: 300},
		{IP: "c", Successes: 0, Attempts: 2},
		{IP: "d", Successes: 2, Attempts: 2, LatencyMS: 90},
	})
	want := []string{"d", "b", "a"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].IP != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
	if got[2].SuccessRate != 0.5 {
		t.Fatalf("success rate %v", got[2].SuccessRate)
	}
}

func TestScanIsBoundedRankedAndUsesAltPorts(t *testing.T) {
	var inflight, maxInflight int32
	var mu sync.Mutex
	ports := map[int]int{}
	probe := func(ctx context.Context, ip string, port int, sni, host string) (time.Duration, error) {
		n := atomic.AddInt32(&inflight, 1)
		defer atomic.AddInt32(&inflight, -1)
		for {
			m := atomic.LoadInt32(&maxInflight)
			if n <= m || atomic.CompareAndSwapInt32(&maxInflight, m, n) {
				break
			}
		}
		mu.Lock()
		ports[port]++
		mu.Unlock()
		if sni != "cdn.example.com" || host != "cdn.example.com" {
			return 0, errors.New("wrong sni/host")
		}
		time.Sleep(2 * time.Millisecond)
		last := net.ParseIP(ip).To4()[3]
		if last%3 != 0 { // two thirds of edges are "filtered"
			return 0, errors.New("reset")
		}
		return time.Duration(10+int(last)) * time.Millisecond, nil
	}
	rep := Scan(context.Background(), ScanConfig{
		SampleSize: 60, AltPortTop: 3, AltPorts: 2, Attempts: 2, Concurrency: 4, RatePerSecond: 2000,
		ProbeTimeout: time.Second, Deadline: 10 * time.Second, SNI: "cdn.example.com", Seed: 7, Probe: probe,
	})
	if maxInflight > 4 {
		t.Fatalf("concurrency bound violated: %d", maxInflight)
	}
	if rep.Probed != 60*2+3*2*2 {
		t.Fatalf("probed %d", rep.Probed)
	}
	if len(rep.Results) == 0 {
		t.Fatal("no clean IPs")
	}
	for i := 1; i < len(rep.Results); i++ {
		a, b := rep.Results[i-1], rep.Results[i]
		if a.SuccessRate < b.SuccessRate || (a.SuccessRate == b.SuccessRate && a.LatencyMS > b.LatencyMS) {
			t.Fatalf("not ranked: %+v before %+v", a, b)
		}
	}
	alt := 0
	for p, n := range ports {
		if p != 443 {
			if !IsCloudflareHTTPSPort(p) {
				t.Fatalf("non-Cloudflare port %d", p)
			}
			alt += n
		}
	}
	if alt != 12 {
		t.Fatalf("alt-port probes = %d", alt)
	}
}

func TestScanRespectsRateLimit(t *testing.T) {
	probe := func(context.Context, string, int, string, string) (time.Duration, error) {
		return time.Millisecond, nil
	}
	start := time.Now()
	rep := Scan(context.Background(), ScanConfig{SampleSize: 10, Attempts: 1, Concurrency: 10, RatePerSecond: 50,
		Deadline: 5 * time.Second, Seed: 1, Probe: probe})
	// 10 probes at 50/s need >= ~180ms; without the limiter this takes ~1ms.
	if el := time.Since(start); el < 150*time.Millisecond {
		t.Fatalf("rate limit not applied: %v", el)
	}
	if rep.Probed != 10 {
		t.Fatalf("probed %d", rep.Probed)
	}
}

func TestScanStopsAtDeadline(t *testing.T) {
	probe := func(ctx context.Context, _ string, _ int, _, _ string) (time.Duration, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	start := time.Now()
	Scan(context.Background(), ScanConfig{SampleSize: 1000, Concurrency: 2, RatePerSecond: 1000, ProbeTimeout: 50 * time.Millisecond,
		Deadline: 300 * time.Millisecond, Seed: 1, Probe: probe})
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("scan overran its deadline: %v", el)
	}
}

func TestCleanIPCacheTTLAndNetworks(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	c := NewCleanIPCache(t.TempDir())
	c.Now = func() time.Time { return now }
	c.TTL = time.Hour
	c.MaxNetworks = 2
	rep := ScanReport{SNI: "x", Results: []CleanIP{{IP: "104.16.0.1", Port: 443, Successes: 1, Attempts: 1}}}
	if err := c.Put("wifi", rep); err != nil {
		t.Fatal(err)
	}
	if got, _, fresh := c.Get("wifi"); !fresh || len(got) != 1 {
		t.Fatalf("fresh entry not returned: %v %v", got, fresh)
	}
	if _, _, fresh := c.Get("mci"); fresh {
		t.Fatal("other network must miss")
	}
	now = now.Add(61 * time.Minute)
	if got, _, fresh := c.Get("wifi"); fresh || len(got) != 1 {
		t.Fatal("expired entry must be stale but still readable")
	}
	// reopen from disk
	c2 := NewCleanIPCache(cacheDirOf(c))
	c2.Now = c.Now
	c2.TTL = 2 * time.Hour
	if _, _, fresh := c2.Get("wifi"); !fresh {
		t.Fatal("cache not persisted")
	}
	_ = c.Put("mci", rep)
	now = now.Add(time.Minute)
	_ = c.Put("irancell", rep)
	if _, _, ok := c.Get("wifi"); ok {
		t.Fatal("oldest network should be evicted")
	}
}

func cacheDirOf(c *CleanIPCache) string { return c.Path[:len(c.Path)-len(CleanIPCacheFile)-1] }

func cdnNode(id string) model.Node {
	return model.Node{ID: id, Name: id, Engine: model.CoreSingBox, Protocol: "vless", Address: "cdn.example.com", Port: 443,
		Params: map[string]string{"uuid": "u", "security": "tls", "type": "ws", "path": "/ws"}}
}

func TestSubstituteCleanIPs(t *testing.T) {
	reality := model.Node{ID: "r", Protocol: "vless", Address: "1.2.3.4", Port: 443, Params: map[string]string{"security": "reality", "type": "tcp"}}
	nodes := []model.Node{reality, cdnNode("c1")}
	clean := []CleanIP{{IP: "104.16.0.10", Port: 2053, Successes: 2, Attempts: 2}, {IP: "104.16.0.11", Port: 443, Successes: 2, Attempts: 2},
		{IP: "104.16.0.12", Port: 443, Successes: 1, Attempts: 2}, {IP: "104.16.0.13", Port: 443, Successes: 1, Attempts: 2}}
	out := SubstituteCleanIPs(nodes, clean, SubstituteOptions{PerNode: 2})
	if len(out) != 4 {
		t.Fatalf("expected 2 originals + 2 clones, got %d", len(out))
	}
	clone := out[2]
	if clone.Address != "104.16.0.11" { // same-port IP preferred
		t.Fatalf("clone address %s", clone.Address)
	}
	if clone.Params["sni"] != "cdn.example.com" || clone.Params["host"] != "cdn.example.com" || clone.Port != 443 {
		t.Fatalf("clone must keep domain as SNI/Host: %+v", clone)
	}
	if ClassOf(clone) != ClassCDNClean || !strings.Contains(clone.ID, "@cf") {
		t.Fatalf("clone class/id: %s %s", ClassOf(clone), clone.ID)
	}
	if nodes[1].Params["sni"] != "" {
		t.Fatal("original params mutated")
	}
	// non-Cloudflare port is not substituted
	odd := cdnNode("odd")
	odd.Port = 8080
	if got := SubstituteCleanIPs([]model.Node{odd}, clean, SubstituteOptions{}); len(got) != 1 {
		t.Fatal("port 8080 is not a Cloudflare TLS port")
	}
	if ScanSNIFromNodes(nodes) != "cdn.example.com" {
		t.Fatal("scan SNI should come from CDN node")
	}
}

func TestApplyAntiDPIHints(t *testing.T) {
	tlsNode := model.Node{ID: "t", Engine: model.CoreSingBox, Protocol: "trojan", Address: "x.example.com", Port: 443, Params: map[string]string{"password": "p"}}
	out := ApplyAntiDPIHints([]model.Node{tlsNode}, Result{Mode: ModeHeavyDPI})
	if out[0].Params["tls_fragment"] != "1" || tlsNode.Params["tls_fragment"] != "" {
		t.Fatal("fragment hint missing or original mutated")
	}
	if got := ApplyAntiDPIHints([]model.Node{tlsNode}, Result{Mode: ModeOpen}); got[0].Params["tls_fragment"] != "" {
		t.Fatal("open network must not fragment")
	}
}
