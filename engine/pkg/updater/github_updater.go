// Package updater checks GitHub Releases / CDN version manifests, verifies SHA-256 checksums,
// and exposes Persian release notes for in-app updates.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// allowedDownloadHosts is the complete allowlist for update downloads. GitHub
// release asset URLs live on github.com and redirect to one of the
// githubusercontent.com asset hosts; every hop must be on this list.
var allowedDownloadHosts = map[string]bool{
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
}

const maxDownloadRedirects = 5

var allowLoopbackForTesting atomic.Bool

// AllowLoopbackDownloadsForTesting lets tests in other packages serve
// manifests and assets from an httptest server on 127.0.0.1. It returns a
// restore function. It is never enabled by production code.
func AllowLoopbackDownloadsForTesting() (restore func()) {
	allowLoopbackForTesting.Store(true)
	return func() { allowLoopbackForTesting.Store(false) }
}

// AllowedDownloadURL reports whether raw is an HTTPS URL on the update host
// allowlist (default port, no credentials).
func AllowedDownloadURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if allowLoopbackForTesting.Load() {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() && (u.Scheme == "http" || u.Scheme == "https") {
			return true
		}
	}
	if u.Scheme != "https" {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	return allowedDownloadHosts[host]
}

func validSHA256Hex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// AssetInfo describes a downloadable platform release artifact.
type AssetInfo struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// VersionManifest matches the version.json file published on GitHub Releases.
type VersionManifest struct {
	Version             string               `json:"version"`
	BuildNumber         int                  `json:"build_number"`
	MinSupportedVersion string               `json:"min_supported_version"`
	ReleasedAt          string               `json:"released_at"`
	ChangelogFA         []string             `json:"changelog_fa"`
	Assets              map[string]AssetInfo `json:"assets"`
	// There is deliberately no signature field: version.json is signed
	// keylessly (Sigstore) over its exact bytes and the bundle is published
	// next to it as version.json.sigstore.json. See sigstore_verify.go.
}

// CheckResult tells the Flutter UI whether an update is available and where to fetch it.
type CheckResult struct {
	UpdateAvailable bool             `json:"update_available"`
	CurrentBuild    int              `json:"current_build"`
	Manifest        *VersionManifest `json:"manifest,omitempty"`
	AssetKey        string           `json:"asset_key,omitempty"`
}

// CheckForUpdate is the build-number-only variant kept for compatibility.
func CheckForUpdate(ctx context.Context, currentBuild int, manifestURLs []string, localProxyPort int) (CheckResult, error) {
	return CheckForUpdateVersion(ctx, currentBuild, "", manifestURLs, localProxyPort)
}

// CheckForUpdateVersion compares both the monotonic build number and the semantic
// version, so a release pipeline that forgets to bump one still cannot offer a
// downgrade or a same-version "update". Every mirror's manifest must pass
// keyless Sigstore verification (VerifyManifestBundle) before it is parsed;
// a mirror that fails is skipped and, if none verifies, the check fails.
func CheckForUpdateVersion(ctx context.Context, currentBuild int, currentVersion string, manifestURLs []string, localProxyPort int) (CheckResult, error) {
	return checkForUpdate(ctx, currentBuild, currentVersion, manifestURLs, localProxyPort, nil)
}

// CheckForUpdateVersionWithVerifier is CheckForUpdateVersion with an injected
// manifest verifier. It exists for tests, which cannot mint a real
// Fulcio/Rekor bundle for the release identity; production code must use
// CheckForUpdateVersion (a nil verifier selects VerifyManifestBundle).
func CheckForUpdateVersionWithVerifier(ctx context.Context, currentBuild int, currentVersion string, manifestURLs []string, localProxyPort int, verify ManifestVerifier) (CheckResult, error) {
	return checkForUpdate(ctx, currentBuild, currentVersion, manifestURLs, localProxyPort, verify)
}

const (
	maxManifestBytes = 512 * 1024
	maxBundleBytes   = 1024 * 1024
)

func checkForUpdate(ctx context.Context, currentBuild int, currentVersion string, manifestURLs []string, localProxyPort int, verify ManifestVerifier) (CheckResult, error) {
	if verify == nil {
		verify = VerifyManifestBundle
	}
	client := &http.Client{Timeout: 8 * time.Second}
	if localProxyPort > 0 {
		if u, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", localProxyPort)); err == nil {
			client.Transport = &http.Transport{Proxy: http.ProxyURL(u)}
		}
	}

	var lastErr error
	for _, mURL := range manifestURLs {
		manifestBytes, err := fetchBytes(ctx, client, mURL, maxManifestBytes)
		if err != nil {
			lastErr = err
			continue
		}
		// The bundle must come from the same mirror as the manifest it
		// signs; mixing mirrors could pair a manifest with a bundle that
		// was never published alongside it.
		bundleBytes, err := fetchBytes(ctx, client, bundleURL(mURL), maxBundleBytes)
		if err != nil {
			lastErr = fmt.Errorf("fetch signature bundle for %s: %w", mURL, err)
			continue
		}
		if err := verify(manifestBytes, bundleBytes); err != nil {
			lastErr = err
			continue
		}
		var m VersionManifest
		if err := json.Unmarshal(manifestBytes, &m); err != nil {
			lastErr = err
			continue
		}
		return CheckResult{
			UpdateAvailable: m.BuildNumber > currentBuild || IsNewerVersion(m.Version, currentVersion),
			CurrentBuild:    currentBuild,
			Manifest:        &m,
			AssetKey:        PlatformAssetKey(),
		}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no update manifest mirrors configured")
	}
	return CheckResult{}, lastErr
}

// bundleURL derives the Sigstore bundle URL for a manifest URL on the same
// mirror: version.json -> version.json.sigstore.json (query/fragment dropped).
func bundleURL(manifestURL string) string {
	u, err := url.Parse(manifestURL)
	if err != nil || u.Path == "" {
		return manifestURL + BundleSuffix
	}
	u.Path += BundleSuffix
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func fetchBytes(ctx context.Context, client *http.Client, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("response from %s exceeds %d bytes", rawURL, maxBytes)
	}
	return body, nil
}

// IsNewerVersion reports whether remote is strictly newer than current using
// numeric dotted segments. A missing or malformed side is treated as older.
func IsNewerVersion(remote, current string) bool {
	remote = strings.TrimSpace(strings.TrimPrefix(remote, "v"))
	current = strings.TrimSpace(strings.TrimPrefix(current, "v"))
	if remote == "" || current == "" {
		return false
	}
	rp := strings.SplitN(remote, "-", 2)[0]
	cp := strings.SplitN(current, "-", 2)[0]
	rSeg := strings.Split(rp, ".")
	cSeg := strings.Split(cp, ".")
	n := len(rSeg)
	if len(cSeg) > n {
		n = len(cSeg)
	}
	for i := 0; i < n; i++ {
		r, rOK := versionSegment(rSeg, i)
		c, cOK := versionSegment(cSeg, i)
		if !rOK && !cOK {
			return false
		}
		if r != c {
			return r > c
		}
	}
	return false
}

func versionSegment(parts []string, i int) (int, bool) {
	if i >= len(parts) {
		return 0, false
	}
	digits := strings.TrimSpace(parts[i])
	if digits == "" {
		return 0, false
	}
	n := 0
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// PlatformAssetKey maps runtime OS/Arch to the version.json asset identifier.
func PlatformAssetKey() string {
	if runtime.GOOS == "android" {
		switch runtime.GOARCH {
		case "arm64":
			return "android_arm64"
		case "amd64":
			return "android_x86_64"
		case "386":
			return "android_x86"
		default:
			return "android_armv7"
		}
	}
	if runtime.GOOS == "windows" {
		if runtime.GOARCH == "arm64" {
			return "windows_arm64_setup"
		}
		// Prefer the installer so the in-app update can run it directly; the
		// portable ZIP remains available as a manual download on the release page.
		return "windows_x64_setup"
	}
	return runtime.GOOS + "_" + runtime.GOARCH
}

// DownloadAndVerify downloads a release installer/APK and checks its SHA-256 digest before installing.
func DownloadAndVerify(ctx context.Context, asset AssetInfo, destPath string, localProxyPort int) error {
	if !AllowedDownloadURL(asset.URL) {
		return fmt.Errorf("update URL host is not on the allowlist: %s", asset.URL)
	}
	if !validSHA256Hex(asset.SHA256) {
		return fmt.Errorf("update asset has no valid SHA-256 digest")
	}
	client := &http.Client{
		Timeout: 3 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxDownloadRedirects {
				return fmt.Errorf("too many redirects")
			}
			if !AllowedDownloadURL(req.URL.String()) {
				return fmt.Errorf("update redirect to a host outside the allowlist: %s", req.URL.Host)
			}
			return nil
		},
	}
	if localProxyPort > 0 {
		if u, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", localProxyPort)); err == nil {
			client.Transport = &http.Transport{Proxy: http.ProxyURL(u)}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	const maxUpdateBytes int64 = 512 << 20
	if resp.ContentLength > maxUpdateBytes {
		return fmt.Errorf("update is too large: %d bytes", resp.ContentLength)
	}

	tmp := destPath + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxUpdateBytes+1))
	if err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if written > maxUpdateBytes {
		f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("update exceeds the %d-byte limit", maxUpdateBytes)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}

	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(asset.SHA256)) {
		_ = os.Remove(tmp)
		return fmt.Errorf("update SHA-256 mismatch: got %s expected %s", got, asset.SHA256)
	}
	return os.Rename(tmp, destPath)
}

// VerifiedDownloadOptions configures DownloadVerifiedUpdate.
type VerifiedDownloadOptions struct {
	CurrentBuild   int
	CurrentVersion string
	ManifestURLs   []string
	// ManifestVerifier overrides keyless bundle verification in tests only;
	// nil selects the production VerifyManifestBundle.
	ManifestVerifier ManifestVerifier
	// AssetKey optionally selects a manifest asset (e.g. "windows_x64").
	// It must belong to the running platform; empty means PlatformAssetKey().
	AssetKey       string
	DestDir        string
	LocalProxyPort int
}

// VerifiedDownload describes an update file that was downloaded and matched
// the SHA-256 in a keyless-verified manifest.
type VerifiedDownload struct {
	Path     string `json:"path"`
	Version  string `json:"version"`
	AssetKey string `json:"asset_key"`
	SHA256   string `json:"sha256"`
}

// AssetKeyAllowedForPlatform reports whether key names an asset for the
// running OS, so a caller cannot make the engine fetch another platform's file.
func AssetKeyAllowedForPlatform(key string) bool {
	return key != "" && strings.HasPrefix(key, runtime.GOOS+"_")
}

// .gz covers the Linux .tar.gz bundle (wave 2.0.0); the download is still
// bound to the keyless-signed manifest URL + SHA-256 and the platform
// asset key, so the extension list is only a sanity gate.
var allowedUpdateExts = map[string]bool{".exe": true, ".zip": true, ".apk": true, ".gz": true}

// DownloadVerifiedUpdate fetches the release manifest, requires a valid
// keyless Sigstore bundle for it, and downloads the platform asset using only
// the URL and SHA-256 from that verified manifest. Callers never supply a
// URL or digest.
func DownloadVerifiedUpdate(ctx context.Context, opts VerifiedDownloadOptions) (VerifiedDownload, error) {
	if opts.DestDir == "" {
		return VerifiedDownload{}, fmt.Errorf("update destination directory is not configured")
	}
	res, err := checkForUpdate(ctx, opts.CurrentBuild, opts.CurrentVersion, opts.ManifestURLs, opts.LocalProxyPort, opts.ManifestVerifier)
	if err != nil {
		return VerifiedDownload{}, err
	}
	if res.Manifest == nil || !res.UpdateAvailable {
		return VerifiedDownload{}, fmt.Errorf("no newer verified release is available")
	}
	key := strings.TrimSpace(opts.AssetKey)
	if key == "" {
		key = res.AssetKey
	}
	if !AssetKeyAllowedForPlatform(key) {
		return VerifiedDownload{}, fmt.Errorf("asset %q is not for this platform", key)
	}
	asset, ok := res.Manifest.Assets[key]
	if !ok {
		return VerifiedDownload{}, fmt.Errorf("verified manifest has no asset %q", key)
	}
	u, err := url.Parse(asset.URL)
	if err != nil {
		return VerifiedDownload{}, fmt.Errorf("invalid asset URL in verified manifest: %w", err)
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if !allowedUpdateExts[ext] {
		return VerifiedDownload{}, fmt.Errorf("unsupported update file type %q", ext)
	}
	if err := os.MkdirAll(opts.DestDir, 0o700); err != nil {
		return VerifiedDownload{}, err
	}
	name := fmt.Sprintf("mlz-vpn-%s-%s%s", sanitizeFileToken(res.Manifest.Version), sanitizeFileToken(key), ext)
	dest := filepath.Join(opts.DestDir, name)
	if err := DownloadAndVerify(ctx, asset, dest, opts.LocalProxyPort); err != nil {
		return VerifiedDownload{}, err
	}
	return VerifiedDownload{
		Path:     dest,
		Version:  res.Manifest.Version,
		AssetKey: key,
		SHA256:   strings.ToLower(strings.TrimSpace(asset.SHA256)),
	}, nil
}

func sanitizeFileToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}
