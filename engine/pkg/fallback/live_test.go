package fallback

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// TestLiveWARP registers a real free WARP device and scans for a reachable
// endpoint. It is opt-in because it talks to Cloudflare:
//
//	MLZ_LIVE_FALLBACK_TESTS=1 go test -run TestLiveWARP -v ./pkg/fallback
//
// Set MLZ_LIVE_WARP_DIR to keep the account (and reuse it with sing-box).
func TestLiveWARP(t *testing.T) {
	if os.Getenv("MLZ_LIVE_FALLBACK_TESTS") != "1" {
		t.Skip("set MLZ_LIVE_FALLBACK_TESTS=1 to run live network tests")
	}
	dir := os.Getenv("MLZ_LIVE_WARP_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := time.Now()
	profile, err := PrepareWARP(ctx, WARPOptions{StateDir: dir})
	if err != nil {
		t.Fatalf("PrepareWARP: %v", err)
	}
	t.Logf("endpoint %s (addr %s / %s) in %s", profile.Endpoint, profile.AddressV4, profile.AddressV6, time.Since(start))
}

// TestLiveWARPThroughSingBox runs the generated WARP config in a real
// sing-box and measures delay through proxy-out via the Clash API, exactly
// like the orchestrator's health check. Needs SINGBOX_BIN as well.
func TestLiveWARPThroughSingBox(t *testing.T) {
	if os.Getenv("MLZ_LIVE_FALLBACK_TESTS") != "1" {
		t.Skip("set MLZ_LIVE_FALLBACK_TESTS=1 to run live network tests")
	}
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		t.Skip("SINGBOX_BIN not set")
	}
	dir := os.Getenv("MLZ_LIVE_WARP_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	profile, err := PrepareWARP(ctx, WARPOptions{StateDir: dir})
	if err != nil {
		t.Fatalf("PrepareWARP: %v", err)
	}
	mixed, _ := cores.AllocateLoopbackPortInt()
	clash, _ := cores.AllocateLoopbackPortInt()
	data, err := cores.BuildSingBoxConfig(cores.SingBoxBuildOptions{
		TunnelMode: model.TunnelModeProxy, LocalMixedPort: mixed, ClashAPIPort: clash, ClashSecret: "live",
		AutoInterface: true, WARP: &profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "warp.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "run", "-c", path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	client := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", clash), "live")
	for i := 0; i < 40 && client.Ready(ctx) != nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	delay, err := client.TestDelay(ctx, "proxy-out", "https://www.gstatic.com/generate_204", 8*time.Second)
	if err != nil {
		t.Fatalf("delay through WARP endpoint: %v", err)
	}
	t.Logf("WARP via %s: %dms", profile.Endpoint, delay)
}
