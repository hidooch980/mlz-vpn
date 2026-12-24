package cores

// Wave 3.0.0: real cores (usque/ByeDPI/Xray-Android/dnstt-Android) and
// honest catalog labels. Fake sidecar scripts stand in for the bundled
// binaries; hash pins are injected exactly like the release workflow.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestWave30CatalogHonesty(t *testing.T) {
	cat := AllInCatalog()
	// Shipped for real in 3.0.0: no "future" label.
	for _, k := range []model.CoreKind{model.CoreUsque, model.CoreByeDPI, model.CorePsiphon, model.CoreLyrebird} {
		if strings.Contains(cat[k].StatusFA, "برنامه آینده") {
			t.Fatalf("%s ships in 3.0.0 but is labelled future: %q", k, cat[k].StatusFA)
		}
	}
	// Not shipped: must say so honestly.
	for _, k := range []model.CoreKind{
		model.CoreAmneziaWG, model.CoreSpoofDPI, model.CoreCloak, model.CoreBrook,
		model.CoreTrojanGo, model.CoreLantern, model.CoreMieru, model.CoreJuicity,
		model.CoreGost, model.CoreChisel, model.CoreArti, model.CoreNaiveProxy,
		model.CoreWSTunnel, model.CoreSlipstream, model.CoreConjure, model.CoreKcptun,
		model.CoreGoodbyeDPI, model.CoreZapret, model.CoreUDP2Raw,
	} {
		if !strings.Contains(cat[k].StatusFA, "برنامه آینده") {
			t.Fatalf("%s is not shipped but lacks honest future label: %q", k, cat[k].StatusFA)
		}
	}
	// dnstt binary ships, server/domain do not: label must say not live.
	if !strings.Contains(cat[model.CoreDNSTT].StatusFA, "زنده نیست") || cat[model.CoreDNSTT].AndroidLib != "libmlz_dnstt.so" {
		t.Fatalf("dnstt label/lib wrong: %+v", cat[model.CoreDNSTT])
	}
	// WebTunnel: no built-in public bridge, feed path is the honest route.
	if !strings.Contains(cat[model.CoreWebTunnel].StatusFA, "فید") {
		t.Fatalf("webtunnel label must name the feed route: %q", cat[model.CoreWebTunnel].StatusFA)
	}
}

func TestWave30UsqueCommand(t *testing.T) {
	args, err := BuildSidecarCommand(model.CoreUsque, "127.0.0.1:18080", "", "",
		model.Node{Params: map[string]string{"config_path": "/data/usque/config.json"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "-c /data/usque/config.json socks -b 127.0.0.1 -p 18080"
	if strings.Join(args, " ") != want {
		t.Fatalf("usque args = %v, want %s", args, want)
	}
	if _, err := BuildSidecarCommand(model.CoreMASQUE, "127.0.0.1:18080", "", "", model.Node{}); err == nil {
		t.Fatal("generic MASQUE without usque config must fail closed")
	}
}

// fakeUsque writes a shell script that mimics usque register + socks.
func fakeSidecar(t *testing.T, dir, name, script string) PinnedBinary {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake sidecar")
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	sum := sha256.Sum256(raw)
	return PinnedBinary{File: name, SHA256: hex.EncodeToString(sum[:])}
}

func TestWave30StartUsqueRegistersAndListens(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"cfg=\"\"\n" +
		"while [ $# -gt 0 ]; do case \"$1\" in -c) cfg=\"$2\"; shift 2;; register) echo '{}' > \"$cfg\"; echo registered; exit 0;; socks) shift; break;; *) shift;; esac; done\n" +
		"port=1080\n" +
		"while [ $# -gt 0 ]; do case \"$1\" in -p) port=\"$2\"; shift 2;; *) shift;; esac; done\n" +
		"exec python3 -c \"import socket,sys; s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); s.bind(('127.0.0.1',int(sys.argv[1]))); s.listen(1); s.accept()\" \"$port\"\n"
	bins := FallbackBinaries{Dir: dir, Usque: fakeSidecar(t, dir, "usque", script)}
	proc, err := StartUsque(context.Background(), bins, filepath.Join(dir, "data"), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Stop()
	if _, err := os.Stat(filepath.Join(dir, "data", "config.json")); err != nil {
		t.Fatalf("usque config not registered: %v", err)
	}
	if proc.SocksAddress() == "" {
		t.Fatal("no socks address")
	}
}

func TestWave30StartUsqueRejectsUnpinnedBinary(t *testing.T) {
	dir := t.TempDir()
	bins := FallbackBinaries{Dir: dir, Usque: PinnedBinary{File: "usque", SHA256: strings.Repeat("0", 64)}}
	_ = os.WriteFile(filepath.Join(dir, "usque"), []byte("#!/bin/sh\n"), 0o755)
	if _, err := StartUsque(context.Background(), bins, filepath.Join(dir, "data"), time.Second); err == nil {
		t.Fatal("hash-mismatched usque must never run")
	}
	bins.Usque.SHA256 = ""
	if _, err := StartUsque(context.Background(), bins, filepath.Join(dir, "data"), time.Second); err == nil {
		t.Fatal("unpinned usque must never run")
	}
}

func TestWave30StartByeDPIListens(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"port=1080\n" +
		"while [ $# -gt 0 ]; do case \"$1\" in --port) port=\"$2\"; shift 2;; *) shift;; esac; done\n" +
		"exec python3 -c \"import socket,sys; s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1); s.bind(('127.0.0.1',int(sys.argv[1]))); s.listen(1); s.accept()\" \"$port\"\n"
	bins := FallbackBinaries{Dir: dir, ByeDPI: fakeSidecar(t, dir, "ciadpi", script)}
	proc, err := StartByeDPI(context.Background(), bins, nil, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Stop()
}

func TestWave30AndroidPinsFailClosed(t *testing.T) {
	// No pins injected in a dev/test build: nothing Android may resolve.
	bins := AndroidFallbackBinaries(t.TempDir())
	for _, p := range []PinnedBinary{bins.Usque, bins.ByeDPI, bins.Xray, bins.DNSTT} {
		if _, err := bins.Resolve(p); err == nil {
			t.Fatalf("%s resolved without a pinned digest", p.File)
		}
	}
	if AndroidXrayAvailable(t.TempDir()) {
		t.Fatal("xray must report unavailable without pinned binary")
	}
	if got := androidLibSHA256("libmlz_unknown.so"); got != "" {
		t.Fatalf("unknown lib pin = %q", got)
	}
}
