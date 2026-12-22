package probe

// Wave 2.2.0 in-app speed test.
//
// A real measurement, never a fabricated number: ping/jitter come from
// repeated generate_204 requests, download from streaming a bounded
// payload, upload from POSTing a bounded generated body. Every phase
// reports measured=false with a zero value when it could not be
// measured, and the whole test is ok=false with an honest Persian
// error only when no phase measured anything. The caller supplies the
// http.Client, so the same code measures the raw connection or the
// tunnel (client routed through the local proxy).

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Speed-test bounds. The caps keep one test from turning into a
// bandwidth bill on a metered Iranian mobile plan.
const (
	// DefaultSpeedTestDownloadBytes is the default download payload.
	DefaultSpeedTestDownloadBytes = 10_000_000
	// MaxSpeedTestDownloadBytes caps the download payload at 25 MB.
	MaxSpeedTestDownloadBytes = 25_000_000
	// DefaultSpeedTestUploadBytes is the default upload payload.
	DefaultSpeedTestUploadBytes = 5_000_000
	// MaxSpeedTestUploadBytes caps the upload payload at 10 MB.
	MaxSpeedTestUploadBytes = 10_000_000
	// DefaultSpeedTestTimeout bounds the whole test by default.
	DefaultSpeedTestTimeout = 40 * time.Second
	// maxSpeedTestTimeout caps a caller-supplied overall timeout.
	maxSpeedTestTimeout = 120 * time.Second
)

// Per-phase caps inside the overall timeout, so a slow download cannot
// starve the upload phase of its chance to measure.
const (
	speedTestPingTimeout     = 10 * time.Second
	speedTestDownloadTimeout = 20 * time.Second
	speedTestUploadTimeout   = 20 * time.Second
	// speedTestPingSamples is the number of measured generate_204
	// requests after one warmup that absorbs DNS/TLS setup.
	speedTestPingSamples = 4
	// speedTestProgressInterval throttles progress callbacks.
	speedTestProgressInterval = 200 * time.Millisecond
)

// Default speed-test endpoints: Cloudflare's speed service (the same
// __down endpoint DefaultThroughputURL uses) and the generate_204
// probe URL from real_delay.go.
const (
	defaultSpeedTestDownloadBase = "https://speed.cloudflare.com/__down"
	defaultSpeedTestUploadURL    = "https://speed.cloudflare.com/__up"
)

// SpeedTestOptions configures RunSpeedTest. Zero values get the safe
// defaults above; byte caps above the hard maxima are clamped down.
type SpeedTestOptions struct {
	DownloadURL      string
	UploadURL        string
	PingURL          string
	MaxDownloadBytes int64
	MaxUploadBytes   int64
	Timeout          time.Duration
}

// SpeedTestResult is the measured outcome. A phase that could not be
// measured has measured=false and a zero value — never an estimate.
type SpeedTestResult struct {
	OK               bool    `json:"ok"`
	DownloadMbps     float64 `json:"download_mbps"`
	UploadMbps       float64 `json:"upload_mbps"`
	PingMS           float64 `json:"ping_ms"`
	JitterMS         float64 `json:"jitter_ms"`
	DownloadMeasured bool    `json:"download_measured"`
	UploadMeasured   bool    `json:"upload_measured"`
	PingMeasured     bool    `json:"ping_measured"`
	MeasuredAtUnix   int64   `json:"measured_at_unix"`
	ErrorFA          string  `json:"error_fa,omitempty"`
}

// SpeedTestProgress is one progress tick. Phase is one of
// "ping", "download", "upload", "done"; Mbps is the live rate for the
// download/upload phases and 0 otherwise.
type SpeedTestProgress struct {
	Phase string  `json:"phase"`
	Mbps  float64 `json:"mbps"`
}

// normalizeSpeedTestOptions applies defaults and clamps the caps.
func normalizeSpeedTestOptions(opts SpeedTestOptions) SpeedTestOptions {
	if opts.MaxDownloadBytes <= 0 {
		opts.MaxDownloadBytes = DefaultSpeedTestDownloadBytes
	}
	if opts.MaxDownloadBytes > MaxSpeedTestDownloadBytes {
		opts.MaxDownloadBytes = MaxSpeedTestDownloadBytes
	}
	if opts.MaxUploadBytes <= 0 {
		opts.MaxUploadBytes = DefaultSpeedTestUploadBytes
	}
	if opts.MaxUploadBytes > MaxSpeedTestUploadBytes {
		opts.MaxUploadBytes = MaxSpeedTestUploadBytes
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultSpeedTestTimeout
	}
	if opts.Timeout > maxSpeedTestTimeout {
		opts.Timeout = maxSpeedTestTimeout
	}
	if opts.DownloadURL == "" {
		opts.DownloadURL = fmt.Sprintf("%s?bytes=%d", defaultSpeedTestDownloadBase, opts.MaxDownloadBytes)
	}
	if opts.UploadURL == "" {
		opts.UploadURL = defaultSpeedTestUploadURL
	}
	if opts.PingURL == "" {
		opts.PingURL = DefaultProbeURL
	}
	return opts
}

// progressEmitter serialises progress callbacks (the upload reader runs
// on a transport goroutine) and tolerates a nil callback.
type progressEmitter struct {
	mu sync.Mutex
	fn func(SpeedTestProgress)
}

func (e *progressEmitter) emit(phase string, mbps float64) {
	if e == nil || e.fn == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fn(SpeedTestProgress{Phase: phase, Mbps: mbps})
}

// RunSpeedTest measures ping/jitter, download and upload in order and
// reports live progress (may be nil). It never invents a number: a
// failed phase stays unmeasured, and ok is true only when at least
// one phase actually measured.
func RunSpeedTest(ctx context.Context, client *http.Client, opts SpeedTestOptions, progress func(SpeedTestProgress)) SpeedTestResult {
	opts = normalizeSpeedTestOptions(opts)
	if client == nil {
		client = &http.Client{}
	}
	emit := &progressEmitter{fn: progress}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	var result SpeedTestResult

	emit.emit("ping", 0)
	if pingMS, jitterMS, ok := measurePing(ctx, client, opts.PingURL); ok {
		result.PingMS, result.JitterMS, result.PingMeasured = pingMS, jitterMS, true
	}

	if mbps, ok := measureDownload(ctx, client, opts, emit); ok {
		result.DownloadMbps, result.DownloadMeasured = mbps, true
	}

	if mbps, ok := measureUpload(ctx, client, opts, emit); ok {
		result.UploadMbps, result.UploadMeasured = mbps, true
	}

	result.MeasuredAtUnix = time.Now().Unix()
	result.OK = result.PingMeasured || result.DownloadMeasured || result.UploadMeasured
	if !result.OK {
		if ctx.Err() == context.Canceled {
			result.ErrorFA = "تست سرعت متوقف شد."
		} else {
			result.ErrorFA = "تست سرعت انجام نشد؛ اتصال به سرور تست برقرار نشد. اینترنت یا VPN را بررسی کنید و دوباره تلاش کنید."
		}
	}
	emit.emit("done", 0)
	return result
}

// measurePing times repeated generate_204 requests. One warmup request
// absorbs DNS/TLS setup and is not counted; ping is the median of the
// measured samples and jitter their mean absolute successive
// difference. At least one answered sample counts as measured.
func measurePing(ctx context.Context, client *http.Client, pingURL string) (pingMS, jitterMS float64, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, speedTestPingTimeout)
	defer cancel()

	var samples []float64
	for i := 0; i < speedTestPingSamples+1; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pingURL, nil)
		if err != nil {
			return 0, 0, false
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			continue
		}
		if i == 0 {
			continue // warmup
		}
		// Nanosecond precision, floored at 1 µs: Windows' coarse clock
		// can report 0 elapsed for a fast loopback answer, and a
		// measured ping must never read as zero (zero means unmeasured).
		sampleMS := float64(time.Since(start).Nanoseconds()) / 1e6
		if sampleMS < 0.001 {
			sampleMS = 0.001
		}
		samples = append(samples, sampleMS)
	}
	if len(samples) == 0 {
		return 0, 0, false
	}
	if len(samples) >= 2 {
		sum := 0.0
		for i := 1; i < len(samples); i++ {
			sum += math.Abs(samples[i] - samples[i-1])
		}
		jitterMS = sum / float64(len(samples)-1)
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		pingMS = sorted[mid]
	} else {
		pingMS = (sorted[mid-1] + sorted[mid]) / 2
	}
	return pingMS, jitterMS, true
}

// mbpsOf converts a byte count over an elapsed duration to Mbps. A
// transfer that finishes inside one timer tick is clamped to 1 ms,
// the same guard MeasureThroughput uses.
func mbpsOf(bytes int64, elapsed time.Duration) float64 {
	secs := elapsed.Seconds()
	if secs < 0.001 {
		secs = 0.001
	}
	return float64(bytes) * 8 / secs / 1e6
}

// measureDownload streams up to MaxDownloadBytes and reports the live
// rate. The clock starts when the response headers arrive. A partial
// transfer (phase timeout on a slow link) still yields the real rate
// observed for the bytes that did arrive; zero bytes is unmeasured.
func measureDownload(ctx context.Context, client *http.Client, opts SpeedTestOptions, emit *progressEmitter) (float64, bool) {
	ctx, cancel := context.WithTimeout(ctx, speedTestDownloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.DownloadURL, nil)
	if err != nil {
		return 0, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false
	}

	start := time.Now()
	body := io.LimitReader(resp.Body, opts.MaxDownloadBytes)
	buf := make([]byte, 32<<10)
	var total int64
	lastEmit := time.Now()
	emit.emit("download", 0)
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			total += int64(n)
			if time.Since(lastEmit) >= speedTestProgressInterval {
				emit.emit("download", mbpsOf(total, time.Since(start)))
				lastEmit = time.Now()
			}
		}
		if readErr != nil {
			break // EOF, or a partial transfer whose rate is still real
		}
	}
	if total == 0 {
		return 0, false
	}
	mbps := mbpsOf(total, time.Since(start))
	emit.emit("download", mbps)
	return mbps, true
}

// countingReader generates a zero payload of a fixed size while
// counting and reporting the bytes the transport actually pulls.
type countingReader struct {
	remaining int64
	sent      int64
	start     time.Time
	emit      *progressEmitter
	lastEmit  time.Time
}

func (r *countingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > r.remaining {
		n = r.remaining
	}
	for i := range p[:n] {
		p[i] = 0
	}
	r.remaining -= n
	r.sent += n
	if time.Since(r.lastEmit) >= speedTestProgressInterval {
		r.emit.emit("upload", mbpsOf(r.sent, time.Since(r.start)))
		r.lastEmit = time.Now()
	}
	return int(n), nil
}

// measureUpload POSTs a generated MaxUploadBytes body and reports the
// live rate. Only a 2xx answer counts as measured: bytes the server
// never acknowledged are not claimed as uploaded.
func measureUpload(ctx context.Context, client *http.Client, opts SpeedTestOptions, emit *progressEmitter) (float64, bool) {
	ctx, cancel := context.WithTimeout(ctx, speedTestUploadTimeout)
	defer cancel()

	body := &countingReader{
		remaining: opts.MaxUploadBytes,
		start:     time.Now(),
		emit:      emit,
		lastEmit:  time.Now(),
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, opts.UploadURL, body)
	if err != nil {
		return 0, false
	}
	req.ContentLength = opts.MaxUploadBytes
	req.Header.Set("Content-Type", "application/octet-stream")
	emit.emit("upload", 0)
	resp, err := client.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false
	}
	if body.sent == 0 {
		return 0, false
	}
	mbps := mbpsOf(body.sent, time.Since(body.start))
	emit.emit("upload", mbps)
	return mbps, true
}
