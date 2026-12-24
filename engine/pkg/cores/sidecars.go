// Package cores coordinates sing-box (primary router/TUN/DNS), Xray-core (companion),
// and the modular All-In Sidecar ecosystem through local SOCKS5 chaining.
package cores

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// SidecarTier defines how a sidecar core is packaged and started.
type SidecarTier int

const (
	// TierEmbeddedGo runs directly inside mlz-engine / mlz-core.aar (no external binary).
	TierEmbeddedGo SidecarTier = 1
	// TierOnDemandBinary uses SHA-256 verified binaries on Windows or nativeLibraryDir on Android.
	TierOnDemandBinary SidecarTier = 2
	// TierPrivilegedWindows requires elevated Windows privileges (WinDivert / raw sockets) during TUN sessions.
	TierPrivilegedWindows SidecarTier = 3
)

// SidecarDescriptor describes metadata, capabilities, and binary checksums for each modular sidecar.
type SidecarDescriptor struct {
	Kind         model.CoreKind `json:"kind"`
	DisplayName  string         `json:"display_name"`
	Tier         SidecarTier    `json:"tier"`
	Capabilities []string       `json:"capabilities"`
	BinaryBase   string         `json:"binary_base,omitempty"`
	AndroidLib   string         `json:"android_lib,omitempty"`
	DownloadURL  string         `json:"download_url,omitempty"`
	SHA256       string         `json:"sha256,omitempty"`
	// StatusFA is the honest availability label shown to the user. Empty
	// means the transport ships in this build; otherwise it names what is
	// missing (binary/server) and the path fails closed until it exists.
	StatusFA string `json:"status_fa,omitempty"`
}

// SidecarRunConfig holds runtime parameters when spinning up a sidecar on loopback.
type SidecarRunConfig struct {
	ListenAddr string
	Username   string
	Password   string
	TargetNode model.Node
	CacheDir   string
	AndroidLib string
}

// SidecarInstance represents a running sidecar bound to a local loopback SOCKS5 endpoint.
type SidecarInstance interface {
	Kind() model.CoreKind
	SocksAddress() string
	Username() string
	Password() string
	Stop() error
}

// AllInCatalog returns the full catalog of supported modular sidecars across Tiers 1-3.
func AllInCatalog() map[model.CoreKind]SidecarDescriptor {
	list := []SidecarDescriptor{
		// Tier 1: Pure-Go Embedded Engines (Android AAR + Windows single binary)
		{Kind: model.CoreAmneziaWG, DisplayName: "AmneziaWG", Tier: TierOnDemandBinary, Capabilities: []string{"wireguard_obfs", "udp", "modern"}, BinaryBase: "amneziawg-go", AndroidLib: "libmlz_amneziawg.so", StatusFA: "برنامه آینده: نیازمند باینری AmneziaWG و سرور؛ کانفیگ و رتبه‌بندی آماده است"},
		{Kind: model.CoreSpoofDPI, DisplayName: "SpoofDPI", Tier: TierEmbeddedGo, Capabilities: []string{"sni_split", "dpi_desync", "bootstrap"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreUsque, DisplayName: "usque (WARP MASQUE)", Tier: TierOnDemandBinary, Capabilities: []string{"http3", "masque", "modern"}, BinaryBase: "usque", AndroidLib: "libmlz_usque.so"},
		{Kind: model.CoreMASQUE, DisplayName: "MASQUE (HTTP/3)", Tier: TierOnDemandBinary, Capabilities: []string{"http3", "masque", "quic", "modern"}, BinaryBase: "usque", AndroidLib: "libmlz_usque.so", StatusFA: "فقط WARP MASQUE با usque واقعی است؛ سرور MASQUE عمومی دیگری در این بسته نیست"},
		{Kind: model.CoreLyrebird, DisplayName: "Lyrebird (obfs4/Snowflake/WebTunnel)", Tier: TierEmbeddedGo, Capabilities: []string{"pluggable_transport", "emergency", "webrtc"}},
		{Kind: model.CoreCloak, DisplayName: "Cloak", Tier: TierEmbeddedGo, Capabilities: []string{"tls_cover", "anti_probing", "modern"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CorePsiphon, DisplayName: "Psiphon Tunnel", Tier: TierEmbeddedGo, Capabilities: []string{"emergency", "multi_transport"}},
		{Kind: model.CoreBrook, DisplayName: "Brook", Tier: TierEmbeddedGo, Capabilities: []string{"emergency", "custom_crypto"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreTrojanGo, DisplayName: "Trojan-Go", Tier: TierEmbeddedGo, Capabilities: []string{"trojan_mux", "ws"}, StatusFA: "برنامه آینده: در این بسته نیست (Trojan در sing-box هست)"},
		{Kind: model.CoreLantern, DisplayName: "Lantern Engine", Tier: TierEmbeddedGo, Capabilities: []string{"emergency", "fronted"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreMieru, DisplayName: "Mieru", Tier: TierEmbeddedGo, Capabilities: []string{"anti_probing", "modern"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreJuicity, DisplayName: "Juicity", Tier: TierEmbeddedGo, Capabilities: []string{"quic", "modern"}, StatusFA: "برنامه آینده: در این بسته نیست (TUIC در sing-box هست)"},
		{Kind: model.CoreGost, DisplayName: "Gost v3", Tier: TierEmbeddedGo, Capabilities: []string{"relay", "chaining"}, StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreChisel, DisplayName: "Chisel", Tier: TierEmbeddedGo, Capabilities: []string{"http_ws_tunnel", "dpi_desync"}, StatusFA: "برنامه آینده: در این بسته نیست"},

		// Tier 2: C/Rust Sidecar Binaries (On-demand Windows SHA-256 / Android nativeLibraryDir .so)
		{Kind: model.CoreByeDPI, DisplayName: "ByeDPI (ciadpi)", Tier: TierOnDemandBinary, Capabilities: []string{"dpi_desync", "bootstrap"}, BinaryBase: "ciadpi", AndroidLib: "libmlz_byedpi.so"},
		{Kind: model.CoreArti, DisplayName: "Arti (Tor Rust)", Tier: TierOnDemandBinary, Capabilities: []string{"tor", "emergency"}, BinaryBase: "arti", AndroidLib: "libmlz_arti.so", StatusFA: "برنامه آینده: Tor واقعی از باندل رسمی اجرا می‌شود، نه Arti"},
		{Kind: model.CoreNaiveProxy, DisplayName: "NaiveProxy", Tier: TierOnDemandBinary, Capabilities: []string{"chrome_tls", "modern"}, BinaryBase: "naive", AndroidLib: "libmlz_naive.so", StatusFA: "برنامه آینده: خروجی Naive در sing-box نیازمند build با with_naive_outbound است؛ در غیر این صورت امن مسدود می‌شود"},
		{Kind: model.CoreWSTunnel, DisplayName: "wstunnel", Tier: TierOnDemandBinary, Capabilities: []string{"ws_tunnel", "udp_over_tcp"}, BinaryBase: "wstunnel", AndroidLib: "libmlz_wstunnel.so", StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreDNSTT, DisplayName: "dnstt (DNS Tunnel, last resort)", Tier: TierOnDemandBinary, Capabilities: []string{"dns_tunnel", "blackout", "last_resort"}, BinaryBase: "dnstt-client", AndroidLib: "libmlz_dnstt.so", StatusFA: "باینری در بسته است ولی سرور و دامنهٔ تونل DNS هنوز نیست؛ تا آن زمان زنده نیست"},
		{Kind: model.CoreSlipstream, DisplayName: "Slipstream (DNS Tunnel)", Tier: TierOnDemandBinary, Capabilities: []string{"dns_tunnel", "quic", "blackout", "last_resort"}, BinaryBase: "slipstream-client", AndroidLib: "libmlz_slipstream.so", StatusFA: "برنامه آینده: نیازمند باینری slipstream-client و سرور Slipstream؛ کانفیگ و رتبه‌بندی آماده است"},
		{Kind: model.CoreWebTunnel, DisplayName: "WebTunnel (Tor PT)", Tier: TierOnDemandBinary, Capabilities: []string{"pluggable_transport", "emergency", "https_cover"}, BinaryBase: "lyrebird", AndroidLib: "libmlz_lyrebird.so", StatusFA: "با lyrebird واقعی اجرا می‌شود؛ پل WebTunnel عمومی داخلی نیست (توزیع رسمی فقط با کپچا/تلگرام است) و پل از فید امضاشده می‌آید"},
		{Kind: model.CoreSnowflake, DisplayName: "Snowflake (Tor PT)", Tier: TierOnDemandBinary, Capabilities: []string{"pluggable_transport", "emergency", "webrtc"}, BinaryBase: "lyrebird", AndroidLib: "libmlz_lyrebird.so", StatusFA: "با lyrebird واقعی اجرا می‌شود؛ پل WebTunnel عمومی داخلی نیست (توزیع رسمی فقط با کپچا/تلگرام است) و پل از فید امضاشده می‌آید"},
		{Kind: model.CoreConjure, DisplayName: "Conjure", Tier: TierOnDemandBinary, Capabilities: []string{"refraction", "emergency", "anti_ip_blocking"}, BinaryBase: "conjure-client", AndroidLib: "libmlz_conjure.so", StatusFA: "برنامه آینده: نیازمند باینری conjure-client و سرور ثبت‌کننده Conjure؛ کانفیگ و رتبه‌بندی آماده است"},
		{Kind: model.CoreKcptun, DisplayName: "kcptun", Tier: TierOnDemandBinary, Capabilities: []string{"kcp", "lossy_udp"}, BinaryBase: "kcptun", AndroidLib: "libmlz_kcptun.so", StatusFA: "برنامه آینده: در این بسته نیست"},

		// Tier 3: Privileged Windows-Only Sidecars (only active during elevated TUN sessions)
		{Kind: model.CoreGoodbyeDPI, DisplayName: "GoodbyeDPI", Tier: TierPrivilegedWindows, Capabilities: []string{"win_windivert", "dpi_desync"}, BinaryBase: "goodbyedpi", StatusFA: "برنامه آینده: در این بسته نیست (ByeDPI واقعی هست)"},
		{Kind: model.CoreZapret, DisplayName: "Zapret", Tier: TierPrivilegedWindows, Capabilities: []string{"dpi_desync"}, BinaryBase: "winws", StatusFA: "برنامه آینده: در این بسته نیست"},
		{Kind: model.CoreUDP2Raw, DisplayName: "udp2raw", Tier: TierPrivilegedWindows, Capabilities: []string{"fake_tcp_udp", "dpi_desync"}, BinaryBase: "udp2raw", StatusFA: "برنامه آینده: در این بسته نیست"},
	}
	out := make(map[model.CoreKind]SidecarDescriptor, len(list))
	for _, d := range list {
		out[d.Kind] = d
	}
	return out
}

// Manager tracks active sidecar instances and resolves their executable or embedded paths.
type Manager struct {
	mu         sync.Mutex
	cacheDir   string
	androidLib string
	catalog    map[model.CoreKind]SidecarDescriptor
	active     map[model.CoreKind]SidecarInstance
	httpClient *http.Client
	isElevated bool
	// sidecarDir holds Tier 2/3 binaries. When elevated it is the install
	// directory (admin-only), never the per-user cache.
	sidecarDir string
}

// NewManager initializes a modular sidecar manager.
func NewManager(cacheDir, androidNativeLibDir string, isElevated bool) *Manager {
	return &Manager{
		cacheDir:   cacheDir,
		androidLib: androidNativeLibDir,
		catalog:    AllInCatalog(),
		active:     make(map[model.CoreKind]SidecarInstance),
		httpClient: &http.Client{Timeout: 45 * time.Second},
		isElevated: isElevated,
		sidecarDir: sidecarDirFor(cacheDir, isElevated),
	}
}

func sidecarDirFor(cacheDir string, isElevated bool) string {
	if isElevated && runtime.GOOS != "android" {
		if dir, err := InstallDir(); err == nil {
			return filepath.Join(dir, "sidecars")
		}
		return ""
	}
	return filepath.Join(cacheDir, "sidecars")
}

// Descriptor returns metadata for a given CoreKind.
func (m *Manager) Descriptor(kind model.CoreKind) (SidecarDescriptor, bool) {
	d, ok := m.catalog[kind]
	return d, ok
}

// ResolveBinaryPath locates an already cached/packaged sidecar binary for Tier 2/3 cores.
func (m *Manager) ResolveBinaryPath(kind model.CoreKind) (string, error) {
	desc, ok := m.catalog[kind]
	if !ok {
		return "", fmt.Errorf("unknown sidecar: %s", kind)
	}
	if desc.Tier == TierEmbeddedGo {
		return "", nil
	}
	if desc.Tier == TierPrivilegedWindows && (runtime.GOOS != "windows" || !m.isElevated) {
		return "", fmt.Errorf("sidecar %s requires elevated Windows TUN mode", kind)
	}

	if runtime.GOOS == "android" {
		if m.androidLib == "" || desc.AndroidLib == "" {
			return "", fmt.Errorf("android native library missing for %s", kind)
		}
		p := filepath.Join(m.androidLib, desc.AndroidLib)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("android sidecar %s not packaged at %s: %w", kind, p, err)
		}
		// Wave 3.0.0: a packaged .so runs only when its SHA-256 matches
		// the per-ABI digest pinned into the engine at build time.
		want := androidLibSHA256(desc.AndroidLib)
		if len(want) != 64 {
			return "", fmt.Errorf("android sidecar %s has no pinned SHA-256 in this build", kind)
		}
		if err := verifyFileSHA256(p, want); err != nil {
			return "", fmt.Errorf("refusing to launch android sidecar %s: %w", kind, err)
		}
		return p, nil
	}

	name := desc.BinaryBase
	if runtime.GOOS == "windows" && name != "" {
		name += ".exe"
	}
	if bundled := bundledSidecarPath(name); bundled != "" { // shipped next to the engine (dnstt.go)
		if err := verifyBundledSidecar(desc.BinaryBase, bundled); err != nil {
			return "", err
		}
		return bundled, nil
	}
	if m.sidecarDir == "" {
		return "", fmt.Errorf("sidecar %s: no trusted sidecar directory", kind)
	}
	p := filepath.Join(m.sidecarDir, name)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("sidecar binary %s not installed at %s: %w", kind, p, err)
	}
	return p, nil
}

// EnsureBinaryDownloaded downloads a Tier 2/3 binary on desktop if missing and verifies SHA-256.
func (m *Manager) EnsureBinaryDownloaded(ctx context.Context, kind model.CoreKind, downloadURL, expectedSHA256 string) (string, error) {
	if runtime.GOOS == "android" {
		return m.ResolveBinaryPath(kind)
	}
	if existing, err := m.ResolveBinaryPath(kind); err == nil {
		return existing, nil
	}
	if m.isElevated {
		// An elevated engine must not fetch and later execute binaries; ship
		// them in the per-machine install instead.
		return "", fmt.Errorf("on-demand sidecar download for %s is disabled in elevated mode", kind)
	}
	desc, ok := m.catalog[kind]
	if !ok {
		return "", fmt.Errorf("unknown sidecar: %s", kind)
	}
	if downloadURL == "" || expectedSHA256 == "" {
		return "", errors.New("missing download URL or SHA-256 digest for on-demand sidecar")
	}

	targetDir := m.sidecarDir
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", err
	}
	name := desc.BinaryBase
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	finalPath := filepath.Join(targetDir, name)
	tmpPath := finalPath + ".tmp"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	actualHash := hex.EncodeToString(h.Sum(nil))
	if actualHash != expectedSHA256 {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("SHA-256 mismatch for %s: got %s want %s", kind, actualHash, expectedSHA256)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return finalPath, nil
}

// StopAll cleanly shuts down all active sidecar subprocesses/instances.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, inst := range m.active {
		_ = inst.Stop()
		delete(m.active, k)
	}
}

// AllocateLoopbackPort picks a free ephemeral TCP port on 127.0.0.1.
func AllocateLoopbackPort() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr, nil
}

// AllocateLoopbackPortInt is the numeric variant used by generated configs.
func AllocateLoopbackPortInt() (int, error) {
	addr, err := AllocateLoopbackPort()
	if err != nil {
		return 0, err
	}
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(portStr)
}

// RandomCredential generates a short random token for local loopback SOCKS5 auth.
func RandomCredential() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// ProcessSidecar wraps an external CLI sidecar binary (Tier 2 / Tier 3).
type ProcessSidecar struct {
	kind  model.CoreKind
	socks string
	user  string
	pass  string
	cmd   *exec.Cmd
	done  chan error
}

func (p *ProcessSidecar) Kind() model.CoreKind { return p.kind }
func (p *ProcessSidecar) SocksAddress() string { return p.socks }
func (p *ProcessSidecar) Username() string     { return p.user }
func (p *ProcessSidecar) Password() string     { return p.pass }

func (p *ProcessSidecar) Stop() error {
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		if p.done != nil {
			<-p.done // reap; no zombie
		}
	}
	return nil
}
