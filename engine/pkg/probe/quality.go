package probe

import (
	"context"
	"io"
	"math"
	"net/http"
	"time"
)

// QualitySample is the measured speed/stability of one server (wave 1.1.0),
// taken through the server itself next to the Real Delay probe: a bounded
// download for throughput and repeated generate_204 probes for jitter.
// Zero values mean "not measured" and score neutrally, never as failure.
type QualitySample struct {
	// ThroughputMbps is the measured download rate through the node.
	ThroughputMbps float64 `json:"throughput_mbps,omitempty"`
	// JitterMS is the mean absolute difference between consecutive delay
	// samples; lower is steadier.
	JitterMS float64 `json:"jitter_ms,omitempty"`
	// Successes/Attempts count the delay samples that answered.
	Successes int `json:"successes,omitempty"`
	Attempts  int `json:"attempts,omitempty"`
	// TestedAt is when the sample was measured.
	TestedAt time.Time `json:"tested_at,omitempty"`
}

// Measured reports whether any quality evidence exists for this sample.
func (q QualitySample) Measured() bool {
	return q.Attempts > 0 || q.ThroughputMbps > 0
}

// DefaultThroughputURL is the bounded download used for the speed sample
// (256 KiB from Cloudflare's speed endpoint, the same one the feed tester
// uses). It is a variable so tests and platforms can point it elsewhere.
var DefaultThroughputURL = "https://speed.cloudflare.com/__down?bytes=262144"

// MaxThroughputBytes caps how much a single speed sample may download, so
// ranking a shortlist never turns into a bandwidth bill for the user.
const MaxThroughputBytes = 512 << 10

// QualityProbeTimeout bounds one node's whole quality sample.
const QualityProbeTimeout = 12 * time.Second

// QualityShortlist is how many top delay-ranked nodes get a quality sample
// before the final ranking. Sampling every feed node would multiply connect
// time and traffic; the shortlist is what the user would actually get.
const QualityShortlist = 8

// JitterFromDelays returns the mean absolute successive difference of delay
// samples in ms. Fewer than two samples have no measurable jitter (0).
func JitterFromDelays(delaysMS []int) float64 {
	if len(delaysMS) < 2 {
		return 0
	}
	sum := 0.0
	for i := 1; i < len(delaysMS); i++ {
		sum += math.Abs(float64(delaysMS[i] - delaysMS[i-1]))
	}
	return sum / float64(len(delaysMS)-1)
}

// ThroughputScore maps Mbps to [0,1] on a log scale: ~1 Mbps is poor (0.25),
// ~10 Mbps good (0.62), ~50+ Mbps excellent (approaching 1). Unmeasured (0)
// is neutral 0.5 so a node without a sample is neither rewarded nor punished.
func ThroughputScore(mbps float64) float64 {
	if mbps <= 0 {
		return 0.5
	}
	return clamp01(math.Log10(1+mbps) / math.Log10(101))
}

// StabilityScore maps a sample to [0,1]: jitter near 0 ms is perfectly
// steady, 150 ms+ of jitter is unusable, and failed samples drag the score
// down proportionally. Unmeasured is neutral 0.5.
func StabilityScore(q QualitySample) float64 {
	if !q.Measured() {
		return 0.5
	}
	jitter := 1.0 - q.JitterMS/150.0
	score := clamp01(jitter)
	if q.Attempts > 0 {
		score *= float64(q.Successes) / float64(q.Attempts)
	}
	return clamp01(score)
}

// QualityScore blends throughput and stability into the single [0,1] term
// the ranking uses. Unmeasured nodes get the neutral 0.5.
func QualityScore(q QualitySample) float64 {
	if !q.Measured() {
		return 0.5
	}
	return clamp01(0.55*ThroughputScore(q.ThroughputMbps) + 0.45*StabilityScore(q))
}

// MeasureThroughput downloads up to MaxThroughputBytes through client (which
// the caller routes through the candidate node) and returns Mbps. The clock
// starts when the response headers arrive, so connection setup is not
// charged against the transfer rate.
func MeasureThroughput(ctx context.Context, client *http.Client, downloadURL string) (float64, error) {
	if downloadURL == "" {
		downloadURL = DefaultThroughputURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	start := time.Now()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, MaxThroughputBytes))
	// A fully buffered local/fast transfer can finish inside one timer
	// tick (seen on Windows CI as elapsed == 0); clamp instead of
	// reporting a spurious unexpected-EOF for bytes that did arrive.
	secs := time.Since(start).Seconds()
	if secs < 0.001 {
		secs = 0.001
	}
	if n == 0 {
		if err != nil {
			return 0, err
		}
		return 0, io.ErrUnexpectedEOF
	}
	return float64(n) * 8 / secs / 1e6, nil
}

// SampleQuality builds a QualitySample from delay samples and a throughput
// measurement. delaysMS holds only the successful samples; attempts counts
// every try, so partial failure shows up as instability.
func SampleQuality(delaysMS []int, attempts int, throughputMbps float64, now time.Time) QualitySample {
	if attempts < len(delaysMS) {
		attempts = len(delaysMS)
	}
	return QualitySample{
		ThroughputMbps: throughputMbps,
		JitterMS:       JitterFromDelays(delaysMS),
		Successes:      len(delaysMS),
		Attempts:       attempts,
		TestedAt:       now,
	}
}
