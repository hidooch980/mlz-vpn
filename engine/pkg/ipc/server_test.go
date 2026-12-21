package ipc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

type noopRunner struct{}

func (noopRunner) StartSingBox(_ context.Context, _ []byte) error { return nil }
func (noopRunner) StopSingBox() error                             { return nil }
func (noopRunner) StartXray(_ context.Context, _ []byte) error    { return nil }
func (noopRunner) StopXray() error                                { return nil }

func TestIPCAuthAndEndpoints(t *testing.T) {
	orch := orchestrator.New(orchestrator.Config{CacheDir: t.TempDir()}, noopRunner{})
	srv := NewServer(orch, "secret-token-123", nil)

	reqNoAuth := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	recNoAuth := httptest.NewRecorder()
	srv.httpServer.Handler.ServeHTTP(recNoAuth, reqNoAuth)
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", recNoAuth.Code)
	}

	reqAuth := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	reqAuth.Header.Set("Authorization", "Bearer secret-token-123")
	recAuth := httptest.NewRecorder()
	srv.httpServer.Handler.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid Bearer token, got %d", recAuth.Code)
	}

	// Test LAN toggle endpoint
	lanBody := bytes.NewBufferString(`{"enabled":true,"use_pin":false}`)
	reqLAN := httptest.NewRequest(http.MethodPost, "/v1/lan", lanBody)
	reqLAN.Header.Set("Authorization", "Bearer secret-token-123")
	recLAN := httptest.NewRecorder()
	srv.httpServer.Handler.ServeHTTP(recLAN, reqLAN)
	if recLAN.Code != http.StatusOK {
		t.Fatalf("expected 200 for /v1/lan, got %d", recLAN.Code)
	}
	var lanResp struct {
		Enabled bool   `json:"enabled"`
		PIN     string `json:"pin"`
	}
	if err := json.Unmarshal(recLAN.Body.Bytes(), &lanResp); err != nil || !lanResp.Enabled || len(lanResp.PIN) != 12 {
		t.Fatalf("unexpected /v1/lan response: %s", recLAN.Body.String())
	}

}

func TestDownloadUpdateUsesEngineVerifiedManifest(t *testing.T) {
	defer updater.AllowLoopbackDownloadsForTesting()()
	assetBytes := []byte("fake-update-archive")
	sum := sha256.Sum256(assetBytes)
	var srv *httptest.Server
	attackerHits := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manifest := func() []byte {
			m := updater.VersionManifest{Version: "9.0.0", BuildNumber: 900, Assets: map[string]updater.AssetInfo{
				updater.PlatformAssetKey(): {URL: srv.URL + "/upd.zip", SHA256: hex.EncodeToString(sum[:])},
			}}
			b, _ := json.Marshal(m)
			return b
		}
		switch r.URL.Path {
		case "/version.json":
			_, _ = w.Write(manifest())
		case "/version.json.sigstore.json":
			// Fixture bundle: hex SHA-256 of the manifest it covers (the
			// real keyless policy is tested in pkg/updater).
			bundleSum := sha256.Sum256(manifest())
			_, _ = w.Write([]byte(hex.EncodeToString(bundleSum[:])))
		case "/upd.zip":
			_, _ = w.Write(assetBytes)
		case "/attacker.zip":
			attackerHits++
			_, _ = w.Write([]byte("evil"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	orch := orchestrator.New(orchestrator.Config{
		CacheDir:       t.TempDir(),
		CurrentBuild:   100,
		CurrentVersion: "1.0.0",
		UpdateManifestVerifier: func(manifest, bundle []byte) error {
			bundleSum := sha256.Sum256(manifest)
			if string(bundle) != hex.EncodeToString(bundleSum[:]) {
				return fmt.Errorf("fixture bundle does not cover manifest")
			}
			return nil
		},
		ManifestURLs: []string{srv.URL + "/version.json"},
	}, noopRunner{})
	s := NewServer(orch, "secret-token-123", nil)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/download-update", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer secret-token-123")
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, req)
		return rec
	}

	// A caller-supplied URL/digest must be ignored.
	evil, _ := json.Marshal(map[string]string{"url": srv.URL + "/attacker.zip", "sha256": strings.Repeat("0", 64), "file_name": "x.exe"})
	rec := post(string(evil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown url/sha fields must be rejected, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = post("")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /v1/download-update, got %d (%s)", rec.Code, rec.Body.String())
	}
	var res updater.VerifiedDownload
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	got, err := os.ReadFile(res.Path)
	if err != nil || string(got) != string(assetBytes) {
		t.Fatalf("expected the verified manifest asset on disk: %v", err)
	}
	if attackerHits != 0 {
		t.Fatal("engine fetched a caller-supplied URL")
	}

	if rec := post(`{"asset_key":"otheros_x64"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for another platform's asset key, got %d", rec.Code)
	}
}

func TestAutoHealRejectsOversizedBody(t *testing.T) {
	orch := orchestrator.New(orchestrator.Config{CacheDir: t.TempDir()}, noopRunner{})
	srv := NewServer(orch, "secret-token-123", nil)
	big := bytes.Repeat([]byte(" "), maxJSONBodyBytes+10)
	big = append(append([]byte(`{"tunnel_mode":"proxy"`), big...), '}')
	req := httptest.NewRequest(http.MethodPost, "/v1/diagnostics/heal", bytes.NewReader(big))
	req.Header.Set("Authorization", "Bearer secret-token-123")
	rec := httptest.NewRecorder()
	srv.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized heal body, got %d", rec.Code)
	}
}
