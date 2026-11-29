package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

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

func TestVerifyManifestSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &VersionManifest{
		Version:     "1.2.0",
		BuildNumber: 200,
		ChangelogFA: []string{"تست"},
	}
	canonical, err := CanonicalManifestBytes(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canonical))
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	if err := VerifyManifestSignature(pubB64, m); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}

	tampered := *m
	tampered.Version = "1.2.1"
	if err := VerifyManifestSignature(pubB64, &tampered); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	unsigned := *m
	unsigned.Signature = ""
	if err := VerifyManifestSignature(pubB64, &unsigned); err == nil {
		t.Fatal("unsigned manifest accepted")
	}
}

func TestCheckForUpdateAndVerifyDownload(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	payload := []byte("mlz-vpn-binary-test-payload")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			_ = json.NewEncoder(w).Encode(VersionManifest{
				Version:     "1.2.0",
				BuildNumber: 200,
				ChangelogFA: []string{"بهبود سرعت اتصال"},
				Assets: map[string]AssetInfo{
					PlatformAssetKey(): {
						URL:    srv.URL + "/asset.bin",
						SHA256: hexSum,
					},
				},
			})
		case "/asset.bin":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	res, err := CheckForUpdateVersion(context.Background(), 100, "1.0.0", []string{srv.URL + "/version.json"}, 0)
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

type signedRelease struct {
	srv  *httptest.Server
	pub  string
	sum  string
	data []byte
}

func newSignedReleaseServer(t *testing.T, mutate func(m *VersionManifest, base string)) signedRelease {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rel := signedRelease{data: []byte("signed-release-payload"), pub: base64.StdEncoding.EncodeToString(pub)}
	s := sha256.Sum256(rel.data)
	rel.sum = hex.EncodeToString(s[:])
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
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
			if mutate != nil {
				mutate(&m, srv.URL)
			}
			canon, _ := CanonicalManifestBytes(&m)
			m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, canon))
			if r.URL.Query().Get("tamper") == "1" {
				m.Version = "9.9.10"
			}
			_ = json.NewEncoder(w).Encode(m)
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

func TestDownloadVerifiedUpdateUsesSignedManifestOnly(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	rel := newSignedReleaseServer(t, nil)
	base := VerifiedDownloadOptions{
		CurrentBuild:    100,
		CurrentVersion:  "1.0.0",
		ManifestURLs:    []string{rel.srv.URL + "/version.json"},
		PublicKeyBase64: rel.pub,
		DestDir:         t.TempDir(),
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
	o.PublicKeyBase64 = ""
	fail("no public key", o)
	o = base
	o.ManifestURLs = []string{rel.srv.URL + "/version.json?tamper=1"}
	fail("tampered manifest", o)
	o = base
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	o.PublicKeyBase64 = base64.StdEncoding.EncodeToString(other)
	fail("wrong key", o)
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
