package probe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// speedTestServer serves ping/download/upload endpoints locally and
// counts the upload bytes it actually received.
func speedTestServer(t *testing.T, uploaded *atomic.Int64) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 32<<10)
		for i := 0; i < 8; i++ { // 256 KiB total
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		uploaded.Add(n)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestRunSpeedTestMeasuresAllPhases(t *testing.T) {
	var uploaded atomic.Int64
	srv := speedTestServer(t, &uploaded)

	var mu sync.Mutex
	var phases []string
	progress := func(p SpeedTestProgress) {
		mu.Lock()
		phases = append(phases, p.Phase)
		mu.Unlock()
	}

	result := RunSpeedTest(context.Background(), srv.Client(), SpeedTestOptions{
		DownloadURL:      srv.URL + "/down",
		UploadURL:        srv.URL + "/up",
		PingURL:          srv.URL + "/ping",
		MaxDownloadBytes: 256 << 10,
		MaxUploadBytes:   128 << 10,
		Timeout:          15 * time.Second,
	}, progress)

	if !result.OK {
		t.Fatalf("local speed test must succeed: %+v", result)
	}
	if result.ErrorFA != "" {
		t.Fatalf("successful test must not carry an error: %q", result.ErrorFA)
	}
	if !result.PingMeasured || result.PingMS <= 0 || result.JitterMS < 0 {
		t.Fatalf("ping must be measured positive: %+v", result)
	}
	if !result.DownloadMeasured || result.DownloadMbps <= 0 {
		t.Fatalf("download must be measured positive: %+v", result)
	}
	if !result.UploadMeasured || result.UploadMbps <= 0 {
		t.Fatalf("upload must be measured positive: %+v", result)
	}
	if result.MeasuredAtUnix <= 0 {
		t.Fatalf("measured_at_unix must be set: %+v", result)
	}
	if got := uploaded.Load(); got != 128<<10 {
		t.Fatalf("server received %d upload bytes, want exactly the %d cap", got, 128<<10)
	}

	// Progress must cover every phase, ending with done.
	seen := map[string]bool{}
	for _, phase := range phases {
		seen[phase] = true
	}
	for _, want := range []string{"ping", "download", "upload", "done"} {
		if !seen[want] {
			t.Fatalf("progress missing phase %q, got %v", want, phases)
		}
	}
	if phases[len(phases)-1] != "done" {
		t.Fatalf("last progress phase must be done, got %v", phases)
	}

	// JSON shape is the contract with the UI.
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		`"ok":true`, `"download_mbps"`, `"upload_mbps"`, `"ping_ms"`,
		`"jitter_ms"`, `"download_measured":true`, `"upload_measured":true`,
		`"ping_measured":true`, `"measured_at_unix"`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("result JSON missing %s: %s", key, raw)
		}
	}
	if strings.Contains(string(raw), "error_fa") {
		t.Fatalf("error_fa must be omitted on success: %s", raw)
	}
}

func TestRunSpeedTestBrokenServerIsHonest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	result := RunSpeedTest(context.Background(), srv.Client(), SpeedTestOptions{
		DownloadURL: srv.URL + "/down",
		UploadURL:   srv.URL + "/up",
		PingURL:     srv.URL + "/ping",
		Timeout:     10 * time.Second,
	}, nil)

	if result.OK {
		t.Fatalf("broken server must yield ok=false: %+v", result)
	}
	if result.ErrorFA == "" {
		t.Fatal("broken server must carry a Persian error_fa")
	}
	if result.PingMeasured || result.DownloadMeasured || result.UploadMeasured {
		t.Fatalf("no phase may claim measured against a broken server: %+v", result)
	}
	if result.PingMS != 0 || result.JitterMS != 0 ||
		result.DownloadMbps != 0 || result.UploadMbps != 0 {
		t.Fatalf("unmeasured values must stay zero, never fabricated: %+v", result)
	}
}

func TestRunSpeedTestPartialFailureStillOK(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	result := RunSpeedTest(context.Background(), srv.Client(), SpeedTestOptions{
		DownloadURL: srv.URL + "/down",
		UploadURL:   srv.URL + "/up",
		PingURL:     srv.URL + "/ping",
		Timeout:     10 * time.Second,
	}, nil)

	if !result.OK || !result.PingMeasured {
		t.Fatalf("one measured phase must make the test ok: %+v", result)
	}
	if result.DownloadMeasured || result.UploadMeasured ||
		result.DownloadMbps != 0 || result.UploadMbps != 0 {
		t.Fatalf("failed phases must stay unmeasured and zero: %+v", result)
	}
	if result.ErrorFA != "" {
		t.Fatalf("partial success must not carry an error: %q", result.ErrorFA)
	}
}

func TestSpeedTestOptionsCapsAndDefaults(t *testing.T) {
	// Defaults: Cloudflare __down/__up, generate_204 ping, bounded
	// payloads, 40 s overall.
	def := normalizeSpeedTestOptions(SpeedTestOptions{})
	if def.MaxDownloadBytes != DefaultSpeedTestDownloadBytes ||
		def.MaxUploadBytes != DefaultSpeedTestUploadBytes ||
		def.Timeout != DefaultSpeedTestTimeout {
		t.Fatalf("defaults wrong: %+v", def)
	}
	if !strings.HasPrefix(def.DownloadURL, "https://speed.cloudflare.com/__down?bytes=") {
		t.Fatalf("default download URL: %q", def.DownloadURL)
	}
	if def.UploadURL != "https://speed.cloudflare.com/__up" {
		t.Fatalf("default upload URL: %q", def.UploadURL)
	}
	if def.PingURL != DefaultProbeURL {
		t.Fatalf("default ping URL: %q", def.PingURL)
	}

	// Hard caps: download 25 MB, upload 10 MB, whatever the caller asks.
	over := normalizeSpeedTestOptions(SpeedTestOptions{
		MaxDownloadBytes: 1 << 40,
		MaxUploadBytes:   1 << 40,
		Timeout:          time.Hour,
	})
	if over.MaxDownloadBytes != MaxSpeedTestDownloadBytes {
		t.Fatalf("download cap = %d, want %d", over.MaxDownloadBytes, MaxSpeedTestDownloadBytes)
	}
	if over.MaxUploadBytes != MaxSpeedTestUploadBytes {
		t.Fatalf("upload cap = %d, want %d", over.MaxUploadBytes, MaxSpeedTestUploadBytes)
	}
	if over.Timeout > maxSpeedTestTimeout {
		t.Fatalf("timeout cap = %v, want <= %v", over.Timeout, maxSpeedTestTimeout)
	}
	if MaxSpeedTestDownloadBytes != 25_000_000 || MaxSpeedTestUploadBytes != 10_000_000 {
		t.Fatal("hard caps must stay 25 MB download / 10 MB upload")
	}
}

func TestRunSpeedTestDownloadCapRespected(t *testing.T) {
	// The server offers far more than the cap; the client must stop
	// at the cap and still report the measured rate for those bytes.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ping":
			w.WriteHeader(http.StatusNoContent)
		case "/up":
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		default:
			chunk := make([]byte, 32<<10)
			for i := 0; i < 64; i++ { // 2 MiB offered
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(srv.Close)

	result := RunSpeedTest(context.Background(), srv.Client(), SpeedTestOptions{
		DownloadURL:      srv.URL + "/down",
		UploadURL:        srv.URL + "/up",
		PingURL:          srv.URL + "/ping",
		MaxDownloadBytes: 64 << 10,
		MaxUploadBytes:   32 << 10,
		Timeout:          15 * time.Second,
	}, nil)
	if !result.OK || !result.DownloadMeasured || result.DownloadMbps <= 0 {
		t.Fatalf("capped download must still measure: %+v", result)
	}
}
