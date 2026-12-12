package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"
)

func sequenceTestFingerprint(value string) string { sum:=sha256.Sum256([]byte(value));return hex.EncodeToString(sum[:]) }

func TestCoreSequencePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "core.sequence")
	if n, err := readCoreSequence(path); err != nil || n != 0 { t.Fatalf("initial sequence: %d %v", n, err) }
	if err := writeCoreSequence(path, 9, sequenceTestFingerprint("catalog-9")); err != nil { t.Fatal(err) }
	if n, err := readCoreSequence(path); err != nil || n != 9 { t.Fatalf("persisted sequence: %d %v", n, err) }
	if err := writeCoreSequence(path, 8, sequenceTestFingerprint("catalog-8")); err == nil { t.Fatal("sequence rollback was accepted") }
	if err := writeCoreSequence(path, 10, sequenceTestFingerprint("catalog-10")); err != nil { t.Fatalf("monotonic sequence advance failed: %v", err) }
	if err := os.WriteFile(path, []byte("not-a-number"), 0o600); err != nil { t.Fatal(err) }
	if _, err := readCoreSequence(path); err == nil { t.Fatal("corrupt sequence state accepted") }
}


func TestCoreSequenceConcurrentWritesNeverRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "core.sequence")
	const writers = 32
	var wg sync.WaitGroup
	for sequence := int64(1); sequence <= writers; sequence++ {
		wg.Add(1)
		go func(value int64) {
			defer wg.Done()
			_ = writeCoreSequence(path, value, sequenceTestFingerprint(strconv.FormatInt(value,10)))
		}(sequence)
	}
	wg.Wait()
	got, err := readCoreSequence(path)
	if err != nil { t.Fatal(err) }
	if got != writers { t.Fatalf("concurrent writes left sequence %d, want %d", got, writers) }
}

func TestCoreUpdateServiceIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Windows-specific integration test") }
	_, err := (CoreUpdateService{}).Check(context.Background(), nil)
	if err == nil { t.Fatal("standalone core update service must reject non-Windows platforms") }
}

func TestCoreUpdateServiceSignedCatalogAndRollback(t *testing.T) {
	if runtime.GOOS != "windows" { t.Skip("requires Windows platform policy") }
	restore := AllowLoopbackDownloadsForTesting()
	defer restore()
	now := time.Now().UTC()
	pub, priv, manifest := signedCoreManifest(t, now)
	release := manifest.Components["sing-box"]
	asset := release.Platforms["windows_amd64"]
	asset.URL = "https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip"
	release.Platforms["windows_amd64"] = asset
	manifest.Components["sing-box"] = release
	raw, err := CanonicalCoreManifestBytes(manifest)
	if err != nil { t.Fatal(err) }
	manifest.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(manifest)
	}))
	defer server.Close()
	manifestURL := server.URL + "/manifest.json"
	service := CoreUpdateService{
		ManifestURL: manifestURL, PublicKeyBase64: pub,
		SequencePath: filepath.Join(t.TempDir(), "core.sequence"),
		Platform: "windows_amd64",
	}
	got, err := service.Check(context.Background(), map[string]string{"sing-box":"1.14.3"})
	if err != nil { t.Fatal(err) }
	if got.Sequence != manifest.Sequence || len(got.Candidates) != 1 { t.Fatalf("unexpected check result: %#v", got) }
	if _, err := service.Check(context.Background(), map[string]string{"sing-box":"1.14.3"}); err != nil {
		t.Fatalf("identical signed catalog retry should be idempotent: %v",err)
	}
	release.Version="1.14.5"
	manifest.Components["sing-box"]=release
	changedRaw,err:=CanonicalCoreManifestBytes(manifest);if err!=nil{t.Fatal(err)}
	manifest.Signature=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,changedRaw))
	if _,err:=service.Check(context.Background(),map[string]string{"sing-box":"1.14.3"});err==nil{
		t.Fatal("same sequence with different signed content was accepted")
	}
}

 
func TestCoreUpdateServiceRunChecksImmediatelyAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan struct{}, 1)
	service := CoreUpdateService{}
	go service.Run(ctx, time.Hour, func() map[string]string { return nil }, func(_ CoreUpdateCheck, _ error) {
		select { case called <- struct{}{}: default: }
		cancel()
	})
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("periodic checker did not perform its immediate check")
	}
}
