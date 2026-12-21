package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fixtureVerifier stands in for the keyless Sigstore verifier in tests that
// exercise manifest fetching/downloading: the fixture bundle is the hex
// SHA-256 of the exact manifest bytes it covers, so tampering with either
// side fails exactly like a real bundle mismatch. The real policy is covered
// by TestVerifySignedEntityKeylessPolicy.
func fixtureVerifier(manifest, bundle []byte) error {
	sum := sha256.Sum256(manifest)
	if string(bundle) != hex.EncodeToString(sum[:]) {
		return fmt.Errorf("fixture bundle does not cover manifest")
	}
	return nil
}

func fixtureBundle(manifest []byte) []byte {
	sum := sha256.Sum256(manifest)
	return []byte(hex.EncodeToString(sum[:]))
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		remote, current string
		want            bool
	}{
		{"1.2.0", "1.0.0", true},
		{"v1.0.1", "1.0.0", true},
		{"1.0.0", "1.0.0", false},
		{"1.0", "1.0.0", false},
		{"1.0.0", "1.0", false},
		{"2.0", "10.0", false},
		{"1.10.0", "1.9.9", true},
		{"1.0.0-beta", "1.0.0", false},
		{"", "1.0.0", false},
	}
	for _, tc := range cases {
		if got := IsNewerVersion(tc.remote, tc.current); got != tc.want {
			t.Fatalf("IsNewerVersion(%q,%q)=%v want %v", tc.remote, tc.current, got, tc.want)
		}
	}
}

func TestCheckForUpdateAndVerifyDownload(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	payload := []byte("mlz-vpn-binary-test-payload")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	manifestBytes, _ := json.Marshal(VersionManifest{
		Version:     "1.2.0",
		BuildNumber: 200,
		ChangelogFA: []string{"بهبود سرعت اتصال"},
		Assets: map[string]AssetInfo{
			PlatformAssetKey(): {URL: "ASSET_URL", SHA256: hexSum},
		},
	})
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			_, _ = w.Write([]byte(strings.Replace(string(manifestBytes), "ASSET_URL", srv.URL+"/asset.bin", 1)))
		case "/version.json.sigstore.json":
			served := []byte(strings.Replace(string(manifestBytes), "ASSET_URL", srv.URL+"/asset.bin", 1))
			_, _ = w.Write(fixtureBundle(served))
		case "/asset.bin":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// The production keyless verifier must reject the fixture bundle.
	if _, err := CheckForUpdateVersion(context.Background(), 100, "1.0.0", []string{srv.URL + "/version.json"}, 0); err == nil {
		t.Fatal("production verifier accepted a non-Sigstore bundle")
	}
	res, err := CheckForUpdateVersionWithVerifier(context.Background(), 100, "1.0.0", []string{srv.URL + "/version.json"}, 0, fixtureVerifier)
	if err != nil {
		t.Fatalf("CheckForUpdate error: %v", err)
	}
	if !res.UpdateAvailable || res.Manifest.Version != "1.2.0" {
		t.Fatalf("expected update available v1.2.0, got %+v", res)
	}

	dest := filepath.Join(t.TempDir(), "asset.bin")
	if err := DownloadAndVerify(context.Background(), res.Manifest.Assets[res.AssetKey], dest, 0); err != nil {
		t.Fatalf("DownloadAndVerify error: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded file content mismatch: %v", err)
	}

	badAsset := AssetInfo{URL: srv.URL + "/asset.bin", SHA256: strings.Repeat("0", 64)}
	if err := DownloadAndVerify(context.Background(), badAsset, dest+".bad", 0); err == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}
}

func TestAllowedDownloadURL(t *testing.T) {
	cases := map[string]bool{
		"https://github.com/hidooch980/mlz-vpn/releases/download/v1/a.exe": true,
		"https://objects.githubusercontent.com/x":                          true,
		"https://release-assets.githubusercontent.com/x":                   true,
		"https://GitHub.com/x":                                             true,
		"http://github.com/x":                                              false,
		"https://github.com:8443/x":                                        false,
		"https://user:pw@github.com/x":                                     false,
		"https://evil.example.com/x":                                       false,
		"https://github.com.evil.example/x":                                false,
		"https://raw.githubusercontent.com/x":                              false,
		"https://127.0.0.1/x":                                              false,
		"http://127.0.0.1:8080/x":                                          false,
		"not a url":                                                        false,
	}
	for raw, want := range cases {
		if got := AllowedDownloadURL(raw); got != want {
			t.Errorf("AllowedDownloadURL(%q) = %v, want %v", raw, got, want)
		}
	}
	restore := AllowLoopbackDownloadsForTesting()
	if !AllowedDownloadURL("http://127.0.0.1:8080/x") {
		t.Error("loopback must be allowed while the test hook is enabled")
	}
	restore()
	if AllowedDownloadURL("http://127.0.0.1:8080/x") {
		t.Error("loopback must be rejected after restore")
	}
}

func TestDownloadAndVerifyRejectsDisallowedHostsAndRedirects(t *testing.T) {
	payload := []byte("x")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	dest := filepath.Join(t.TempDir(), "a.bin")

	if err := DownloadAndVerify(context.Background(), AssetInfo{URL: "https://evil.example.com/a.exe", SHA256: hexSum}, dest, 0); err == nil {
		t.Fatal("expected non-allowlisted host to be rejected")
	}

	defer AllowLoopbackDownloadsForTesting()()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/a.exe", http.StatusFound)
	}))
	defer srv.Close()
	err := DownloadAndVerify(context.Background(), AssetInfo{URL: srv.URL + "/a.exe", SHA256: hexSum}, dest, 0)
	if err == nil || !strings.Contains(err.Error(), "allowlist") {
		t.Fatalf("expected redirect outside the allowlist to be rejected, got %v", err)
	}
	if err := DownloadAndVerify(context.Background(), AssetInfo{URL: srv.URL + "/a.exe", SHA256: "abc"}, dest, 0); err == nil {
		t.Fatal("expected malformed SHA-256 to be rejected")
	}
}

type verifiedRelease struct {
	srv  *httptest.Server
	sum  string
	data []byte
}

// newVerifiedReleaseServer serves a manifest plus its fixture bundle on the
// same mirror, exactly like a release publishes version.json and
// version.json.sigstore.json side by side.
func newVerifiedReleaseServer(t *testing.T) verifiedRelease {
	t.Helper()
	rel := verifiedRelease{data: []byte("verified-release-payload")}
	sum := sha256.Sum256(rel.data)
	rel.sum = hex.EncodeToString(sum[:])
	var srv *httptest.Server
	manifest := func() []byte {
		m := VersionManifest{
			Version:     "9.9.9",
			BuildNumber: 999,
			Assets: map[string]AssetInfo{
				PlatformAssetKey():         {URL: srv.URL + "/dl/app.zip", SHA256: rel.sum},
				"otheros_x64":              {URL: srv.URL + "/dl/other.zip", SHA256: rel.sum},
				runtime.GOOS + "_evil":     {URL: "https://evil.example.com/app.zip", SHA256: rel.sum},
				runtime.GOOS + "_badext":   {URL: srv.URL + "/dl/app.msi", SHA256: rel.sum},
				runtime.GOOS + "_wrongsha": {URL: srv.URL + "/dl/app.zip", SHA256: strings.Repeat("a", 64)},
			},
		}
		b, _ := json.Marshal(m)
		return b
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			b := manifest()
			if r.URL.Query().Get("tamper") == "1" {
				b = []byte(strings.Replace(string(b), "9.9.9", "9.9.10", 1))
			}
			_, _ = w.Write(b)
		case "/version.json.sigstore.json":
			_, _ = w.Write(fixtureBundle(manifest()))
		case "/dl/app.zip", "/dl/other.zip", "/dl/app.msi":
			_, _ = w.Write(rel.data)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	rel.srv = srv
	return rel
}

func TestDownloadVerifiedUpdateUsesVerifiedManifestOnly(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	rel := newVerifiedReleaseServer(t)
	base := VerifiedDownloadOptions{
		CurrentBuild:     100,
		CurrentVersion:   "1.0.0",
		ManifestURLs:     []string{rel.srv.URL + "/version.json"},
		ManifestVerifier: fixtureVerifier,
		DestDir:          t.TempDir(),
	}

	got, err := DownloadVerifiedUpdate(context.Background(), base)
	if err != nil {
		t.Fatalf("verified download failed: %v", err)
	}
	if got.Version != "9.9.9" || got.AssetKey != PlatformAssetKey() || got.SHA256 != rel.sum {
		t.Fatalf("unexpected result: %+v", got)
	}
	if filepath.Dir(got.Path) != base.DestDir || filepath.Ext(got.Path) != ".zip" {
		t.Fatalf("unexpected path %q", got.Path)
	}
	if b, _ := os.ReadFile(got.Path); string(b) != string(rel.data) {
		t.Fatal("downloaded content mismatch")
	}

	fail := func(name string, opts VerifiedDownloadOptions) {
		t.Helper()
		if _, err := DownloadVerifiedUpdate(context.Background(), opts); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	o := base
	o.ManifestVerifier = nil // production keyless verifier rejects the fixture bundle
	fail("production verifier vs fixture bundle", o)
	o = base
	o.ManifestURLs = []string{rel.srv.URL + "/version.json?tamper=1"}
	fail("tampered manifest", o)
	o = base
	o.ManifestURLs = []string{rel.srv.URL + "/missing/version.json"}
	fail("missing manifest and bundle", o)
	o = base
	o.AssetKey = "otheros_x64"
	fail("other platform asset", o)
	o = base
	o.AssetKey = runtime.GOOS + "_evil"
	fail("non-allowlisted host in manifest", o)
	o = base
	o.AssetKey = runtime.GOOS + "_badext"
	fail("unsupported extension", o)
	o = base
	o.AssetKey = runtime.GOOS + "_wrongsha"
	fail("digest mismatch", o)
	o = base
	o.CurrentBuild, o.CurrentVersion = 999, "9.9.9"
	fail("not newer", o)
}
