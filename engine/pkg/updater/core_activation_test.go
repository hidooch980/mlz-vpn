package updater

import (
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

func testActivePointer(version, body string) ActiveCorePointer {
	sum:=sha256.Sum256([]byte(body))
	return ActiveCorePointer{Version:version,EntryPoint:"sing-box.exe",SHA256:hex.EncodeToString(sum[:])}
}

func TestActivateVerifiedCoreRollsBackOnHealthFailure(t *testing.T) {
	root:=t.TempDir()
	coreDir:=filepath.Join(root,"cores","sing-box","1.0.0")
	if err:=os.MkdirAll(coreDir,0o700);err!=nil{t.Fatal(err)}
	payload:=[]byte("trusted core")
	sum:=sha256.Sum256(payload)
	if err:=os.WriteFile(filepath.Join(coreDir,"sing-box.exe"),payload,0o700);err!=nil{t.Fatal(err)}
	asset:=CoreAsset{ArchiveFormat:"zip",EntryPoint:"sing-box.exe",Files:[]CoreArchiveFile{{Path:"sing-box.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(sum[:])}}}
	activeDir:=filepath.Join(root,"active")
	if err:=os.MkdirAll(activeDir,0o700);err!=nil{t.Fatal(err)}
	pointerPath:=filepath.Join(activeDir,"sing-box.active")
	previous:=testActivePointer("0.9.0","previous")
	if err:=writeActivePointer(pointerPath,previous);err!=nil{t.Fatal(err)}
	gate:=func()(func(),error){return func(){},nil}
	err:=activateCoreFromVerifiedAsset(root,"sing-box","1.0.0",asset,gate,func(InstalledCore)error{return os.ErrInvalid})
	if err==nil{t.Fatal("failed health check accepted")}
	got,ok,err:=readActivePointer(pointerPath)
	if err!=nil||!ok||got!=previous{t.Fatalf("rollback did not restore previous pointer: %+v %v",got,err)}
	if err:=RecoverCoreActivation(root,"sing-box");err!=nil{t.Fatalf("uncommitted transaction recovery failed: %v",err)}
	if err:=activateCoreFromVerifiedAsset(root,"sing-box","1.0.0",asset,gate,func(InstalledCore)error{return nil});err!=nil{t.Fatal(err)}
	got,ok,err=readActivePointer(pointerPath)
	if err!=nil||!ok||got.Version!="1.0.0"||got.SHA256!=hex.EncodeToString(sum[:]){t.Fatalf("successful activation pointer mismatch: %+v %v",got,err)}
}

func TestActivateVerifiedCoreRequiresDisconnectedGateAndHealthCheck(t *testing.T) {
	if err:=activateCoreFromVerifiedAsset(t.TempDir(),"sing-box","1.0.0",CoreAsset{},nil,nil);err==nil{t.Fatal("activation without safety gates accepted")}
}

func TestRecoverCoreActivationRestoresUncommittedJournal(t *testing.T) {
	root:=t.TempDir()
	active:=filepath.Join(root,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	pointerPath:=filepath.Join(active,"sing-box.active")
	previous:=testActivePointer("0.9.0","old")
	candidate:=testActivePointer("1.0.0","new")
	if err:=writeActivePointer(pointerPath,candidate);err!=nil{t.Fatal(err)}
	journal:=activationJournal{Previous:previous,Candidate:candidate,HadPrevious:true}
	if err:=writeActivationJournal(filepath.Join(active,"sing-box.pending"),journal);err!=nil{t.Fatal(err)}
	if err:=RecoverCoreActivation(root,"sing-box");err!=nil{t.Fatal(err)}
	got,ok,err:=readActivePointer(pointerPath)
	if err!=nil||!ok||got!=previous{t.Fatalf("crash recovery did not restore old pointer: %+v %v",got,err)}
	if _,err:=os.Stat(filepath.Join(active,"sing-box.pending"));!os.IsNotExist(err){t.Fatal("recovered journal was not removed")}
}

func TestRecoverCoreActivationKeepsCommittedJournal(t *testing.T) {
	root:=t.TempDir()
	active:=filepath.Join(root,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	pointerPath:=filepath.Join(active,"sing-box.active")
	previous:=testActivePointer("0.9.0","old")
	candidate:=testActivePointer("1.0.0","new")
	if err:=writeActivePointer(pointerPath,previous);err!=nil{t.Fatal(err)}
	journal:=activationJournal{Previous:previous,Candidate:candidate,HadPrevious:true,Committed:true}
	if err:=writeActivationJournal(filepath.Join(active,"sing-box.pending"),journal);err!=nil{t.Fatal(err)}
	if err:=RecoverCoreActivation(root,"sing-box");err!=nil{t.Fatal(err)}
	got,ok,err:=readActivePointer(pointerPath)
	if err!=nil||!ok||got!=candidate{t.Fatalf("committed recovery lost candidate: %+v %v",got,err)}
}

func TestReadActiveCorePointerRejectsMalformedAndUnsupportedComponent(t *testing.T) {
	root:=t.TempDir()
	active:=filepath.Join(root,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	raw:=[]byte("{\"version\":\"1.0.0\",\"version\":\"2.0.0\"}")
	if err:=os.WriteFile(filepath.Join(active,"sing-box.active"),raw,0o600);err!=nil{t.Fatal(err)}
	if _,_,err:=ReadActiveCorePointer(root,"sing-box");err==nil{t.Fatal("duplicate active pointer key accepted")}
	if _,_,err:=ReadActiveCorePointer(root,"tor");err==nil{t.Fatal("unsupported component pointer accepted")}
}

func TestVerifiedCoreAssetRequiresSignedV2AndExactRelease(t *testing.T) {
	now:=time.Now().UTC()
	pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	payload:=[]byte("signed archive")
	sum:=sha256.Sum256(payload)
	asset:=CoreAsset{URL:"https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip",SHA256:hex.EncodeToString(sum[:]),Size:int64(len(payload)),ArchiveFormat:"zip",EntryPoint:"bin/sing-box.exe",Files:[]CoreArchiveFile{{Path:"bin/sing-box.exe",Size:4,SHA256:hex.EncodeToString(sum[:])}}}
	manifest:=&CoreManifest{Schema:CoreManifestSchemaV2,Sequence:5,IssuedAt:now.Add(-time.Minute),ExpiresAt:now.Add(time.Hour),Components:map[string]CoreRelease{"sing-box":{Version:"1.0.0",Platforms:map[string]CoreAsset{"windows_amd64":asset}}}}
	raw,err:=CanonicalCoreManifestBytes(manifest);if err!=nil{t.Fatal(err)}
	manifest.Signature=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw))
	got,err:=verifiedCoreAssetFromManifest(manifest,base64.StdEncoding.EncodeToString(pub),now,4,"sing-box","1.0.0","windows_amd64")
	if err!=nil||got.EntryPoint!=asset.EntryPoint{t.Fatalf("valid signed v2 asset rejected: %+v %v",got,err)}
	if _,err:=verifiedCoreAssetFromManifest(manifest,base64.StdEncoding.EncodeToString(pub),now,4,"sing-box","2.0.0","windows_amd64");err==nil{t.Fatal("unlisted version accepted")}
	if _,err:=verifiedCoreAssetFromManifest(manifest,base64.StdEncoding.EncodeToString(pub),now,4,"sing-box","1.0.0","android_arm64");err==nil{t.Fatal("unsupported platform accepted")}
	tampered:=*manifest
	tampered.Sequence++
	if _,err:=verifiedCoreAssetFromManifest(&tampered,base64.StdEncoding.EncodeToString(pub),now,4,"sing-box","1.0.0","windows_amd64");err==nil{t.Fatal("tampered catalog accepted")}
	legacy:=*manifest
	legacy.Schema=CoreManifestSchema
	if _,err:=verifiedCoreAssetFromManifest(&legacy,base64.StdEncoding.EncodeToString(pub),now,4,"sing-box","1.0.0","windows_amd64");err==nil{t.Fatal("v1 catalog accepted for activation")}
}
