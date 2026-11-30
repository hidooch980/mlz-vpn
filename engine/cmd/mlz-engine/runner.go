package main

import (
	"log"
	"path/filepath"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
)

// SHA-256 digests of the bundled cores, embedded by the release workflow:
//
//	-X main.singBoxSHA256=<hex> -X main.xraySHA256=<hex>
//
// The elevated (TUN) engine refuses to launch a core whose digest differs.
var (
	singBoxSHA256 = ""
	xraySHA256    = ""
)

// newRunner picks the core runner for the engine's privilege level and the
// directory for downloaded update installers ("" = orchestrator default).
//
// Proxy mode runs as the user and may use the per-user cache and PATH. TUN
// mode runs elevated via UAC, so it loads cores only from the install dir
// (Program Files for the per-machine installer), checks embedded digests,
// keeps generated configs and update installers under the install dir, and
// never consults PATH or per-user directories.
func newRunner(elevated bool, cacheDir string) (*cores.DesktopRunner, string) {
	if !elevated {
		return cores.NewDesktopRunner(filepath.Join(cacheDir, "cores"), filepath.Join(cacheDir, "configs")), ""
	}
	installDir, err := cores.InstallDir()
	if err != nil {
		log.Fatalf("cannot resolve install directory for elevated mode: %v", err)
	}
	if singBoxSHA256 == "" || xraySHA256 == "" {
		log.Printf("warning: no embedded core digests (dev build); elevated mode only enforces the install-dir location")
	}
	runner := cores.NewElevatedDesktopRunner(installDir, filepath.Join(installDir, "runtime"), map[string]string{
		"sing-box": singBoxSHA256,
		"xray":     xraySHA256,
	})
	return runner, filepath.Join(installDir, "updates")
}
