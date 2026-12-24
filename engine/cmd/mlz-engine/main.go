// Command mlz-engine runs the MLZ VPN Go orchestrator on Windows (and Desktop)
// in either unprivileged Proxy mode or on-demand UAC-elevated TUN mode.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/ipc"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/mirrors"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// version and buildNumber are overridden at build time with -ldflags -X.
var (
	version     = "3.1.0"
	buildNumber = "310"

	// The feed has its own Ed25519 identity. Update manifests are signed
	// keylessly (Sigstore) by the GitHub Actions release workflow, so there
	// is no long-lived release key in this binary at all; compromise of the
	// frequently used feed signer cannot authorize an application update.
	feedPublicKey = "6ZcGl3tK1+MmN/ix3C14i//iC8kyBWt7vagvP7NfWm8="
	// feedPublicKeyNext is the rotation slot (wave 1.1.0): empty until the
	// owner starts a feed-key rotation, then it holds the next public key
	// while both keys are trusted. See docs/FEED-KEY-ROTATION-FA.md.
	feedPublicKeyNext = ""

	// manifestURLs lists where version.json is published. Only the GitHub
	// release asset exists; version.json is not committed to main. Its
	// keyless Sigstore bundle is fetched from the same mirror
	// (version.json.sigstore.json) and verified before the manifest is read.
	manifestURLs = []string{
		"https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json",
	}

	// feedURLs are the built-in signed-feed mirrors, tried in order.
	feedURLs = []string{
		"https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
		"https://cdn.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
		// Wave 2.1.0 extra public mirrors; signature verified on all.
		"https://gcore.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
		"https://fastly.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
		"https://cdn.statically.io/gh/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
	}

	// independentFeedMirrorURLs / independentManifestMirrorURLs are the
	// owner-operated mirror slots (wave 1.1.0, adapter-ready): empty until
	// the owner deploys the VPS mirror (docs/MIRROR-DEPLOY-FA.md), then they
	// hold its HTTPS URLs. Every response is verified whichever mirror
	// served it (feed signature; keyless bundle for the manifest), so a
	// mirror can withhold data but never forge it.
	independentFeedMirrorURLs     []string
	independentManifestMirrorURLs []string
)

// allFeedURLs / allManifestURLs are the full failover orders: built-ins
// first, then the sanitized independent mirrors.
func allFeedURLs() []string { return mirrors.Merge(feedURLs, independentFeedMirrorURLs) }
func allManifestURLs() []string {
	return mirrors.Merge(manifestURLs, independentManifestMirrorURLs)
}

func main() {
	modeFlag := flag.String("mode", "proxy", "tunnel mode: proxy | tun")
	ipcPort := flag.Int("ipc-port", 47890, "loopback IPC control port")
	instancePort := flag.Int("instance-port", 47891, "loopback single-instance lock port")
	token := flag.String("token", "", "bearer auth token for IPC API")
	cacheDir := flag.String("cache-dir", defaultCacheDir(), "directory for config cache and sidecars")
	ruleDir := flag.String("ruleset-dir", "./rules", "directory containing geosite-ir.srs and geoip-ir.srs")
	flag.Parse()

	elevated := *modeFlag == string(model.TunnelModeTUN)
	runner, updateDir := newRunner(elevated, *cacheDir)

	build, err := strconv.Atoi(buildNumber)
	if err != nil || build <= 0 {
		build = 100
	}

	orch := orchestrator.New(orchestrator.Config{
		CurrentBuild:   build,
		CurrentVersion: version,
		CacheDir:       *cacheDir,
		RuleSetDir:     *ruleDir,
		IsElevated:     elevated,
		UpdateDir:      updateDir,
		LocalMixedPort: 10809,
		LANSharePort:   10808,
		ClashAPIPort:   9090,
		FeedSource: subscription.FeedSourceConfig{
			PublicKeyBase64:     feedPublicKey,
			NextPublicKeyBase64: feedPublicKeyNext,
			EmbeddedSeeds:       subscription.EmbeddedSeeds(),
			FeedURLs:            allFeedURLs(),
		},
		ManifestURLs: allManifestURLs(),
	}, runner)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go orch.StartBackgroundSync(ctx)

	// One engine instance per machine: a stale proxy/TUN engine would otherwise
	// fight over sing-box's mixed and Clash API ports.
	var lockLn net.Listener
	for attempt := 0; attempt < 50; attempt++ {
		lockLn, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *instancePort))
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if lockLn == nil {
		log.Printf("another mlz-engine instance is already running: %v", err)
		return
	}
	defer lockLn.Close()

	addr := fmt.Sprintf("127.0.0.1:%d", *ipcPort)
	ipcLn, listenErr := net.Listen("tcp", addr)
	if listenErr != nil {
		log.Printf("cannot bind IPC listener on %s: %v", addr, listenErr)
		return
	}
	srv := ipc.NewServer(orch, *token, cancel)

	go func() {
		log.Printf("mlz-engine listening on http://%s (mode=%s, version=%s)", addr, *modeFlag, version)
		if err := srv.Serve(ipcLn); err != nil && err != http.ErrServerClosed {
			log.Printf("IPC server stopped: %v", err)
		}
	}()

	<-ctx.Done()
	_ = orch.Disconnect()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)
}

func defaultCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "./cache"
	}
	return filepath.Join(dir, "mlz-vpn")
}
