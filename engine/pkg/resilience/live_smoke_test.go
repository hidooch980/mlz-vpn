package resilience

import (
	"context"
	"os"
	"testing"
	"time"
)

// Live smoke checks against the real network. Skipped unless MLZ_LIVE_SMOKE=1:
//
//	MLZ_LIVE_SMOKE=1 go test -run LiveSmoke -v ./pkg/resilience
//
// Run on a real device in Iran to see what the detector and scanner report.
func TestLiveSmokeDetector(t *testing.T) {
	if os.Getenv("MLZ_LIVE_SMOKE") != "1" {
		t.Skip("set MLZ_LIVE_SMOKE=1")
	}
	start := time.Now()
	r := NewDetector(nil).Detect(context.Background())
	t.Logf("mode=%s udp_blocked=%v sni_filtering=%v dns_poisoned=%v cf=%v fastly=%v domestic=%v in %v",
		r.Mode, r.UDPBlocked, r.SNIFiltering, r.DNSPoisoned, r.Cloudflare, r.Fastly, r.DomesticOK, time.Since(start).Round(time.Millisecond))
	t.Logf("signals=%+v", r.Signals)
	t.Logf("fa: %s — %s", r.TitleFA, r.AdviceFA)
}

func TestLiveSmokeCleanIPScan(t *testing.T) {
	if os.Getenv("MLZ_LIVE_SMOKE") != "1" {
		t.Skip("set MLZ_LIVE_SMOKE=1")
	}
	cfg := MobileScanConfig()
	cfg.SampleSize = 24
	rep := Scan(context.Background(), cfg)
	t.Logf("probed=%d clean=%d in %dms (sni=%s)", rep.Probed, len(rep.Results), rep.DurationMS, rep.SNI)
	for i, c := range rep.Results {
		if i == 10 {
			break
		}
		t.Logf("#%d %s:%d success=%d/%d latency=%dms", i+1, c.IP, c.Port, c.Successes, c.Attempts, c.LatencyMS)
	}
	if len(rep.Results) == 0 {
		t.Fatal("no Cloudflare edge answered")
	}
}
