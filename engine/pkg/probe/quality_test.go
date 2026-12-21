package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestJitterAndQualityScores(t *testing.T) {
	if got := JitterFromDelays([]int{100, 110, 90, 100}); got != 13.333333333333334 {
		t.Fatalf("jitter = %v", got)
	}
	if JitterFromDelays([]int{100}) != 0 || JitterFromDelays(nil) != 0 {
		t.Fatal("single sample must have zero jitter")
	}
	if QualityScore(QualitySample{}) != 0.5 {
		t.Fatal("unmeasured quality must be neutral 0.5")
	}
	steady := QualitySample{ThroughputMbps: 40, JitterMS: 2, Successes: 3, Attempts: 3}
	flaky := QualitySample{ThroughputMbps: 0.5, JitterMS: 120, Successes: 1, Attempts: 3}
	if QualityScore(steady) < 0.85 {
		t.Fatalf("steady fast sample should score high: %v", QualityScore(steady))
	}
	if QualityScore(flaky) > 0.25 {
		t.Fatalf("flaky slow sample should score low: %v", QualityScore(flaky))
	}
	if ThroughputScore(0) != 0.5 || ThroughputScore(100) < 0.99 {
		t.Fatal("throughput score scale wrong")
	}
}

// Wave 1.1.0 ranking: a slightly higher-ping but fast/steady server beats a
// lower-ping server that is slow and jittery; with no samples at all the
// pre-1.1.0 delay order is preserved exactly.
func TestPrioritizeUsesMeasuredQuality(t *testing.T) {
	lowPingFlaky := res("flaky", "DE", "shadowsocks", 60, nil)
	lowPingFlaky.Quality = QualitySample{ThroughputMbps: 0.4, JitterMS: 130, Successes: 1, Attempts: 3}
	higherPingSteady := res("steady", "DE", "shadowsocks", 110, nil)
	higherPingSteady.Quality = QualitySample{ThroughputMbps: 45, JitterMS: 3, Successes: 3, Attempts: 3}

	got := Prioritize([]ProbeResult{lowPingFlaky, higherPingSteady},
		PriorityInput{Mode: model.EngineModeAuto, Now: fixedNow})
	if got[0].Node.ID != "steady" {
		t.Fatalf("fast steady server must win, got %v (scores %v, %v)",
			ids(got), got[0].FinalScore, got[1].FinalScore)
	}

	// Same pair without quality samples: lower ping wins, as before.
	a := res("flaky", "DE", "shadowsocks", 60, nil)
	b := res("steady", "DE", "shadowsocks", 110, nil)
	got = Prioritize([]ProbeResult{a, b}, PriorityInput{Mode: model.EngineModeAuto, Now: fixedNow})
	if got[0].Node.ID != "flaky" {
		t.Fatalf("unmeasured pair must keep delay order, got %v", ids(got))
	}

	// In fast/gaming mode quality weighs even more.
	got = Prioritize([]ProbeResult{lowPingFlaky, higherPingSteady},
		PriorityInput{Mode: model.EngineModeSingBoxFast, Now: fixedNow})
	if got[0].Node.ID != "steady" {
		t.Fatalf("fast mode must prefer measured speed, got %v", ids(got))
	}
}

func TestMeasureThroughputAgainstLocalServer(t *testing.T) {
	payload := make([]byte, 256<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	mbps, err := MeasureThroughput(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if mbps <= 0 {
		t.Fatalf("throughput must be positive, got %v", mbps)
	}
}

func TestSummarizeCountriesWithHealthReport(t *testing.T) {
	node := func(id, region string) model.Node {
		return model.Node{ID: id, Region: region, Protocol: "shadowsocks", Address: id, Port: 1}
	}
	de1, de2, nl1 := node("de1", "DE"), node("de2", "DE"), node("nl1", "NL")
	tested := time.Unix(1_800_000_000, 0)
	health := map[string]NodeHealth{
		NodeKey(de1): {DelayMS: 80, TestedAt: tested,
			Quality: QualitySample{ThroughputMbps: 25, JitterMS: 4, Successes: 3, Attempts: 3}},
		NodeKey(de2): {DelayMS: 0, TestedAt: tested.Add(time.Minute)},
		NodeKey(nl1): {DelayMS: 50, TestedAt: tested},
	}
	got := SummarizeCountriesWithHealth([]model.Node{de1, de2, nl1}, health)
	byCode := map[string]CountrySummary{}
	for _, row := range got {
		byCode[row.Code] = row
	}
	de := byCode["DE"]
	if de.ServerCount != 2 || de.HealthyCount != 1 || de.BestPingMS != 80 {
		t.Fatalf("bad DE health row %+v", de)
	}
	if de.LastTestedUnix != tested.Add(time.Minute).Unix() {
		t.Fatalf("last tested must be the newest probe, got %d", de.LastTestedUnix)
	}
	if de.BestThroughputMbps != 25 || de.BestJitterMS != 4 {
		t.Fatalf("quality fields missing: %+v", de)
	}
	if nl := byCode["NL"]; nl.HealthyCount != 1 || nl.BestThroughputMbps != 0 {
		t.Fatalf("unmeasured throughput must stay 0, got %+v", nl)
	}
}
