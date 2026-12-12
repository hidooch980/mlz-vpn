package updater

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestV2ManifestRequiresSignedArchiveInventory(t *testing.T) {
	now := time.Now().UTC()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	payload := []byte("verified executable")
	sum := sha256.Sum256(payload)
	asset := CoreAsset{
		URL: "https://github.com/hidooch980/mlz-vpn/releases/download/cores/core.zip",
		SHA256: hex.EncodeToString(make([]byte, 32)), Size: 1024,
		ArchiveFormat: "zip", EntryPoint: "bin/core.exe",
		Files: []CoreArchiveFile{{Path:"bin/core.exe", Size:int64(len(payload)), SHA256:hex.EncodeToString(sum[:])}},
	}
	m := &CoreManifest{Schema:CoreManifestSchemaV2, Sequence:4, IssuedAt:now.Add(-time.Minute), ExpiresAt:now.Add(time.Hour),
		Components:map[string]CoreRelease{"sing-box":{Version:"1.14.5",Platforms:map[string]CoreAsset{"windows_amd64":asset}}}}
	raw, err := CanonicalCoreManifestBytes(m)
	if err != nil { t.Fatal(err) }
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	if err := VerifyCoreManifest(base64.StdEncoding.EncodeToString(pub), m, now, 3); err != nil {
		t.Fatalf("valid v2 manifest rejected: %v", err)
	}
	bad := *m
	release := bad.Components["sing-box"]
	broken := release.Platforms["windows_amd64"]
	broken.Files = nil
	release.Platforms["windows_amd64"] = broken
	bad.Components = map[string]CoreRelease{"sing-box":release}
	if err := VerifyCoreManifest(base64.StdEncoding.EncodeToString(pub), &bad, now, 3); err == nil {
		t.Fatal("v2 manifest without signed member inventory accepted")
	}
}

func TestExtractVerifiedCoreArchive(t *testing.T) {
	payload := []byte("verified executable")
	sum := sha256.Sum256(payload)
	asset := CoreAsset{ArchiveFormat:"zip",EntryPoint:"bin/core.exe",Files:[]CoreArchiveFile{{Path:"bin/core.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(sum[:])}}}
	archivePath := filepath.Join(t.TempDir(),"core.zip")
	file, err := os.Create(archivePath)
	if err != nil { t.Fatal(err) }
	zw := zip.NewWriter(file)
	header := &zip.FileHeader{Name:"bin/core.exe",Method:zip.Deflate}
	header.SetMode(0100755)
	entry, err := zw.CreateHeader(header)
	if err != nil { t.Fatal(err) }
	if _, err := entry.Write(payload); err != nil { t.Fatal(err) }
	if err := zw.Close(); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }
	archiveBytes, err := os.ReadFile(archivePath)
	if err != nil { t.Fatal(err) }
	archiveSum := sha256.Sum256(archiveBytes)
	asset.Size = int64(len(archiveBytes))
	asset.SHA256 = hex.EncodeToString(archiveSum[:])

	destParent := filepath.Join(t.TempDir(),"staged")
	if err:=os.MkdirAll(destParent,0o700);err!=nil{t.Fatal(err)}
	dest := filepath.Join(destParent,"version-1")
	if err := ExtractVerifiedCoreArchive(archivePath,dest,asset); err != nil {
		t.Fatalf("valid archive rejected: %v",err)
	}
	got, err := os.ReadFile(filepath.Join(dest,"bin","core.exe"))
	if err != nil || string(got) != string(payload) { t.Fatalf("extracted file mismatch: %v",err) }
	if err := ExtractVerifiedCoreArchive(archivePath,dest,asset); err == nil {
		t.Fatal("existing destination accepted")
	}
}

func TestArchiveInventoryRejectsTraversalAndCaseCollision(t *testing.T) {
	digest := hex.EncodeToString(make([]byte,32))
	for _, files := range [][]CoreArchiveFile{
		{{Path:"../evil.exe",Size:1,SHA256:digest}},
		{{Path:"Core.exe",Size:1,SHA256:digest},{Path:"core.exe",Size:1,SHA256:digest}},
		{{Path:"CON.exe",Size:1,SHA256:digest}},
		{{Path:"folder./core.exe",Size:1,SHA256:digest}},
		{{Path:"a",Size:1,SHA256:digest},{Path:"a/core.exe",Size:1,SHA256:digest}},
		{{Path:"A/core.exe",Size:1,SHA256:digest},{Path:"a/other.exe",Size:1,SHA256:digest}},
	} {
		entryPoint := files[len(files)-1].Path
		asset := CoreAsset{ArchiveFormat:"zip",EntryPoint:entryPoint,Files:files}
		if err := validateCoreArchiveInventory(asset); err == nil { t.Fatal("unsafe inventory accepted") }
	}
}

func TestVerifyInstalledCoreReleaseUsesSignedHashes(t *testing.T) {
	payload := []byte("verified installed core")
	sum := sha256.Sum256(payload)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root,"bin"),0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root,"bin","core.exe"),payload,0o700); err != nil { t.Fatal(err) }
	asset := CoreAsset{ArchiveFormat:"zip",EntryPoint:"bin/core.exe",Files:[]CoreArchiveFile{{Path:"bin/core.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(sum[:])}}}
	installed, err := VerifyInstalledCoreRelease(root,"1.2.3",asset)
	if err != nil { t.Fatal(err) }
	if installed.Version != "1.2.3" || installed.EntryPointPath != filepath.Join(root,"bin","core.exe") {
		t.Fatalf("unexpected installed inventory: %+v",installed)
	}
	if err := os.WriteFile(filepath.Join(root,"bin","core.exe"),[]byte("tampered"),0o700); err != nil { t.Fatal(err) }
	if _, err := VerifyInstalledCoreRelease(root,"1.2.3",asset); err == nil {
		t.Fatal("tampered installed binary accepted")
	}
}

func TestVerifyInstalledCoreReleaseRejectsUnexpectedFiles(t *testing.T) {
	payload:=[]byte("expected")
	sum:=sha256.Sum256(payload)
	root:=t.TempDir()
	if err:=os.WriteFile(filepath.Join(root,"core.exe"),payload,0o700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(root,"unexpected.dll"),[]byte("extra"),0o600);err!=nil{t.Fatal(err)}
	asset:=CoreAsset{ArchiveFormat:"zip",EntryPoint:"core.exe",Files:[]CoreArchiveFile{{Path:"core.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(sum[:])}}}
	if _,err:=VerifyInstalledCoreRelease(root,"1.0.0",asset);err==nil{t.Fatal("unexpected installed file accepted")}
}

func TestPublishCoreDirectoryNoReplacePreservesExistingDestination(t *testing.T) {
	parent:=t.TempDir()
	source:=filepath.Join(parent,"candidate")
	destination:=filepath.Join(parent,"active")
	if err:=os.Mkdir(source,0o700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(source,"core.exe"),[]byte("candidate"),0o700);err!=nil{t.Fatal(err)}
	if err:=os.Mkdir(destination,0o700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(destination,"core.exe"),[]byte("existing"),0o700);err!=nil{t.Fatal(err)}
	if err:=publishCoreDirectoryNoReplace(source,destination);err==nil{t.Fatal("existing destination was replaced")}
	got,err:=os.ReadFile(filepath.Join(destination,"core.exe"));if err!=nil{t.Fatal(err)}
	if string(got)!="existing"{t.Fatalf("existing directory content changed: %q",got)}
	if _,err:=os.Stat(filepath.Join(source,"core.exe"));err!=nil{t.Fatalf("candidate source unexpectedly moved: %v",err)}
}

func TestExtractVerifiedCoreArchiveRejectsSymlinkParent(t *testing.T) {
	root:=t.TempDir()
	target:=t.TempDir()
	link:=filepath.Join(root,"link")
	if err:=os.Symlink(target,link);err!=nil{t.Skipf("symlink unavailable: %v",err)}
	payload:=[]byte("x")
	memberSum:=sha256.Sum256(payload)
	archivePath:=filepath.Join(root,"archive.zip")
	file,err:=os.Create(archivePath);if err!=nil{t.Fatal(err)}
	zw:=zip.NewWriter(file)
	entry,err:=zw.Create("sing-box.exe");if err!=nil{t.Fatal(err)}
	if _,err:=entry.Write(payload);err!=nil{t.Fatal(err)}
	if err:=zw.Close();err!=nil{t.Fatal(err)}
	if err:=file.Close();err!=nil{t.Fatal(err)}
	archiveBytes,err:=os.ReadFile(archivePath);if err!=nil{t.Fatal(err)}
	archiveSum:=sha256.Sum256(archiveBytes)
	asset:=CoreAsset{ArchiveFormat:"zip",EntryPoint:"sing-box.exe",Size:int64(len(archiveBytes)),SHA256:hex.EncodeToString(archiveSum[:]),Files:[]CoreArchiveFile{{Path:"sing-box.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(memberSum[:])}}}
	if err:=ExtractVerifiedCoreArchive(archivePath,filepath.Join(link,"version"),asset);err==nil{
		t.Fatal("extraction through symlinked parent accepted")
	}
}
