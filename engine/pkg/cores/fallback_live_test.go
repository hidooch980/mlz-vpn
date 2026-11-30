package cores

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

// Live sidecar tests. They need real network access and the bundled
// binaries, so they only run when explicitly requested:
//
//	MLZ_LIVE_FALLBACK_TESTS=1 MLZ_FALLBACK_CORES_DIR=/path/to/cores \
//	  go test -run TestLive -v ./pkg/cores
//
// The directory must hold psiphon-tunnel-core, tor and lyrebird (".exe" on
// Windows); the test pins whatever digests it finds there.
func liveBins(t *testing.T) FallbackBinaries {
	t.Helper()
	if os.Getenv("MLZ_LIVE_FALLBACK_TESTS") != "1" {
		t.Skip("set MLZ_LIVE_FALLBACK_TESTS=1 to run live network tests")
	}
	dir := os.Getenv("MLZ_FALLBACK_CORES_DIR")
	if dir == "" {
		t.Skip("MLZ_FALLBACK_CORES_DIR not set")
	}
	bins := DefaultFallbackBinaries()
	bins.Dir = dir
	for _, p := range []*PinnedBinary{&bins.Psiphon, &bins.Tor, &bins.Lyrebird} {
		sum, err := fileSHA256(filepath.Join(dir, p.File))
		if err != nil {
			t.Skipf("%s missing: %v", p.File, err)
		}
		p.SHA256 = sum
	}
	return bins
}

func TestLivePsiphon(t *testing.T) {
	bins := liveBins(t)
	start := time.Now()
	proc, err := StartPsiphon(context.Background(), bins, t.TempDir(), 90*time.Second)
	if err != nil {
		t.Fatalf("psiphon: %v", err)
	}
	defer proc.Stop()
	t.Logf("psiphon ready on %s after %s", proc.SocksAddress(), time.Since(start))
	fetchThroughSocks(t, proc.SocksAddress())
}

func TestLiveTor(t *testing.T) {
	bins := liveBins(t)
	start := time.Now()
	proc, err := StartTor(context.Background(), bins, t.TempDir(), 180*time.Second)
	if err != nil {
		t.Fatalf("tor: %v", err)
	}
	defer proc.Stop()
	t.Logf("tor ready on %s after %s", proc.SocksAddress(), time.Since(start))
	fetchThroughSocks(t, proc.SocksAddress())
}

func fetchThroughSocks(t *testing.T, addr string) {
	t.Helper()
	d, err := proxy.SOCKS5("tcp", addr, nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, a string) (net.Conn, error) {
			return d.(proxy.ContextDialer).DialContext(ctx, network, a)
		},
	}}
	resp, err := client.Get("https://www.gstatic.com/generate_204")
	if err != nil {
		t.Fatalf("request through %s failed: %v", addr, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("unexpected status %d", resp.StatusCode)
	}
}
