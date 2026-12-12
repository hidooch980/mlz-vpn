package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/hex"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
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

func TestSignedV2CandidateDownloadExtractAndActivatePipeline(t *testing.T) {
	if runtime.GOOS!="windows"{t.Skip("requires Windows core pipeline")}
	restore:=AllowLoopbackDownloadsForTesting();defer restore()
	now:=time.Now().UTC()
	pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	executable:=[]byte("signed test core executable")
	memberHash:=sha256.Sum256(executable)
	var archive bytes.Buffer
	zw:=zip.NewWriter(&archive)
	header:=&zip.FileHeader{Name:"sing-box.exe",Method:zip.Deflate}
	header.SetMode(0100755)
	entry,err:=zw.CreateHeader(header);if err!=nil{t.Fatal(err)}
	if _,err:=entry.Write(executable);err!=nil{t.Fatal(err)}
	if err:=zw.Close();err!=nil{t.Fatal(err)}
	archiveBytes:=append([]byte(nil),archive.Bytes()...)
	archiveHash:=sha256.Sum256(archiveBytes)
	var manifest *CoreManifest
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path {
		case "/manifest":
			_ = json.NewEncoder(w).Encode(manifest)
		case "/archive.zip":
			_,_=w.Write(archiveBytes)
		default:
			http.NotFound(w,r)
		}
	}))
	defer server.Close()
	asset:=CoreAsset{URL:server.URL+"/archive.zip",SHA256:hex.EncodeToString(archiveHash[:]),Size:int64(len(archiveBytes)),ArchiveFormat:"zip",EntryPoint:"sing-box.exe",Files:[]CoreArchiveFile{{Path:"sing-box.exe",Size:int64(len(executable)),SHA256:hex.EncodeToString(memberHash[:])}}}
	platform,err:=currentWindowsCorePlatform();if err!=nil{t.Fatal(err)}
	manifest=&CoreManifest{Schema:CoreManifestSchemaV2,Sequence:12,IssuedAt:now.Add(-time.Minute),ExpiresAt:now.Add(time.Hour),Components:map[string]CoreRelease{"sing-box":{Version:"1.0.0",Platforms:map[string]CoreAsset{platform:asset}}}}
	sign:=func(){
		raw,err:=CanonicalCoreManifestBytes(manifest);if err!=nil{t.Fatal(err)}
		manifest.Signature=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw))
	}
	sign()
	root:=t.TempDir()
	service:=CoreUpdateService{ManifestURL:server.URL+"/manifest",PublicKeyBase64:base64.StdEncoding.EncodeToString(pub),SequencePath:filepath.Join(root,"state","sequence"),Platform:platform}
	ctx:=context.Background()
	check,err:=service.Check(ctx,map[string]string{"sing-box":"0.9.0"});if err!=nil{t.Fatal(err)}
	archivePath:=filepath.Join(root,"downloads","sing-box.zip")
	if err:=service.DownloadCandidate(ctx,check,"sing-box","1.0.0",archivePath,0);err!=nil{t.Fatal(err)}
	componentRoot:=filepath.Join(root,"cores","sing-box")
	if err:=os.MkdirAll(componentRoot,0o700);err!=nil{t.Fatal(err)}
	versionDir:=filepath.Join(componentRoot,"1.0.0")
	if err:=service.ExtractCandidate(check,"sing-box","1.0.0",archivePath,versionDir);err!=nil{t.Fatal(err)}
	gate:=func()(func(),error){return func(){},nil}
	health:=func(installed InstalledCore)error{
		info,err:=os.Stat(installed.EntryPointPath)
		if err!=nil||!info.Mode().IsRegular(){return fmt.Errorf("candidate entrypoint unavailable: %v",err)}
		return nil
	}
	if err:=service.ActivateCandidate(root,check,"sing-box","1.0.0",gate,health);err!=nil{t.Fatal(err)}
	pointer,ok,err:=ReadActiveCorePointer(root,"sing-box")
	if err!=nil||!ok||pointer.Version!="1.0.0"||pointer.SHA256!=hex.EncodeToString(memberHash[:]){t.Fatalf("active pointer mismatch: %+v %v",pointer,err)}
	manifest.Sequence=13
	release:=manifest.Components["sing-box"];release.Version="1.1.0";manifest.Components["sing-box"]=release;sign()
	newer,err:=service.Check(ctx,map[string]string{"sing-box":"1.0.0"});if err!=nil{t.Fatal(err)}
	if err:=service.DownloadCandidate(ctx,check,"sing-box","1.0.0",filepath.Join(root,"stale.zip"),0);err==nil{t.Fatal("stale candidate was usable after newer catalog acceptance")}
	if newer.Sequence!=13{t.Fatalf("new sequence was not accepted: %d",newer.Sequence)}
}
