package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadVerifiedCoreAsset(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	payload := []byte("signed-core-archive")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "staging", "sing-box.zip")
	asset := CoreAsset{URL:server.URL, SHA256:hex.EncodeToString(sum[:]), Size:int64(len(payload))}
	if err := DownloadVerifiedCoreAsset(context.Background(), asset, dest, 0); err != nil {
		t.Fatalf("valid asset rejected: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) { t.Fatalf("staged content mismatch: %v", err) }
}

func TestDownloadVerifiedCoreAssetRejectsSizeAndDigestMismatch(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	payload := []byte("core-payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	sum := sha256.Sum256(payload)
	dir := t.TempDir()
	asset := CoreAsset{URL:server.URL, SHA256:hex.EncodeToString(sum[:]), Size:int64(len(payload)+1)}
	if err := DownloadVerifiedCoreAsset(context.Background(), asset, filepath.Join(dir,"bad-size.zip"), 0); err == nil {
		t.Fatal("wrong asset size accepted")
	}
	asset.Size = int64(len(payload))
	asset.SHA256 = hex.EncodeToString(make([]byte,32))
	if err := DownloadVerifiedCoreAsset(context.Background(), asset, filepath.Join(dir,"bad-hash.zip"), 0); err == nil {
		t.Fatal("wrong asset digest accepted")
	}
	entries, err := os.ReadDir(dir)
	if err != nil { t.Fatal(err) }
	if len(entries) != 0 { t.Fatalf("failed downloads left staged files: %v", entries) }
}

func TestDownloadVerifiedCoreAssetNeverOverwritesExistingDestination(t *testing.T) {
	defer AllowLoopbackDownloadsForTesting()()
	payload := []byte("new-core-payload")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "versioned", "sing-box.zip")
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("previous-staged-artifact")
	if err := os.WriteFile(dest, original, 0o600); err != nil {
		t.Fatal(err)
	}
	asset := CoreAsset{URL: server.URL, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(payload))}
	if err := DownloadVerifiedCoreAsset(context.Background(), asset, dest, 0); err == nil {
		t.Fatal("download unexpectedly replaced an existing staged artifact")
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("existing artifact changed: got %q", got)
	}
}
