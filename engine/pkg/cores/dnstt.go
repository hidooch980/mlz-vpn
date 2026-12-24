package cores

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// buildDNSTTArgs maps a dnstt node to dnstt-client flags:
//
//	dnstt-client (-udp ADDR | -dot ADDR | -doh URL) -pubkey HEX DOMAIN LOCALADDR
//
// resolver_type udp is the shutdown-friendly choice (the ISP recursive
// resolver is often the only path left); doh stays the default for feed nodes
// that only set "doh" (backwards compatible).
func buildDNSTTArgs(listenAddr string, target model.Node) ([]string, error) {
	p := target.Params
	domain := strings.TrimSpace(p["domain"])
	pubkey := strings.TrimSpace(p["pubkey"])
	if domain == "" || pubkey == "" {
		return nil, fmt.Errorf("dnstt requires domain and pubkey")
	}
	resolver := strings.TrimSpace(p["resolver"])
	var transport []string
	switch strings.ToLower(strings.TrimSpace(p["resolver_type"])) {
	case "udp":
		if resolver == "" {
			return nil, fmt.Errorf("dnstt udp mode requires a resolver address")
		}
		transport = []string{"-udp", resolver}
	case "dot":
		if resolver == "" {
			return nil, fmt.Errorf("dnstt dot mode requires a resolver address")
		}
		transport = []string{"-dot", resolver}
	default:
		doh := firstNonEmpty(resolver, p["doh"], "https://dns.google/dns-query")
		transport = []string{"-doh", doh}
	}
	args := append(transport, "-pubkey", pubkey)
	if fp := strings.TrimSpace(p["utls"]); fp != "" {
		args = append(args, "-utls", fp)
	}
	return append(args, domain, listenAddr), nil
}

func dnsttSocksCredentials(target model.Node) (string, string) {
	return target.Params["socks_user"], target.Params["socks_pass"]
}

// pinnedDNSTTClientSHA256 is the SHA-256 of the dnstt-client.exe built and
// bundled by the release workflow, injected with
//
//	-ldflags "-X github.com/mlz-vpn/mlz-vpn/engine/pkg/cores.pinnedDNSTTClientSHA256=..."
//
// Like the sing-box/Xray digests of the elevated runner, a release build
// refuses to start a bundled sidecar whose digest differs. Dev builds without
// a digest only get the install-directory restriction.
var pinnedDNSTTClientSHA256 string

// bundledSidecarSHA256 maps a bundled sidecar base name to its pinned digest.
func bundledSidecarSHA256(base string) string {
	switch base {
	case "dnstt-client":
		return strings.ToLower(strings.TrimSpace(pinnedDNSTTClientSHA256))
	case "usque":
		return strings.ToLower(strings.TrimSpace(pinnedUsqueSHA256))
	case "ciadpi":
		return strings.ToLower(strings.TrimSpace(pinnedByeDPISHA256))
	}
	return ""
}

// androidLibSHA256 maps a bundled Android libmlz_*.so to its per-ABI
// pinned digest (wave 3.0.0). Empty means this build does not ship that
// binary for this ABI and it must never execute.
func androidLibSHA256(lib string) string {
	bins := AndroidFallbackBinaries(".")
	for _, p := range []PinnedBinary{bins.Psiphon, bins.Tor, bins.Lyrebird, bins.Usque, bins.ByeDPI, bins.Xray, bins.DNSTT} {
		if p.File == lib {
			return strings.ToLower(strings.TrimSpace(p.SHA256))
		}
	}
	return ""
}

// verifyBundledSidecar checks a bundled sidecar against its pinned digest.
func verifyBundledSidecar(base, path string) error {
	if want := bundledSidecarSHA256(base); want != "" {
		if err := verifyFileSHA256(path, want); err != nil {
			return fmt.Errorf("refusing to launch bundled sidecar %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

// bundledSidecarPath finds sidecars shipped by the installer in <exe>/cores.
func bundledSidecarPath(name string) string {
	if name == "" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "cores", name)
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return p
	}
	return ""
}
