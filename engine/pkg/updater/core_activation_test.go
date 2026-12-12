package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestActivateVerifiedCoreRollsBackOnHealthFailure(t *testing.T) {
	root:=t.TempDir()
	coreDir:=filepath.Join(root,"cores","sing-box","1.0.0")
	if err:=os.MkdirAll(coreDir,0o700);err!=nil{t.Fatal(err)}
	payload:=[]byte("trusted core")
	sum:=sha256.Sum256(payload)
	if err:=os.WriteFile(filepath.Join(coreDir,"core.exe"),payload,0o700);err!=nil{t.Fatal(err)}
	asset:=CoreAsset{ArchiveFormat:"zip",EntryPoint:"core.exe",Files:[]CoreArchiveFile{{Path:"core.exe",Size:int64(len(payload)),SHA256:hex.EncodeToString(sum[:])}}}
	activeDir:=filepath.Join(root,"active")
	if err:=os.MkdirAll(activeDir,0o700);err!=nil{t.Fatal(err)}
	pointer:=filepath.Join(activeDir,"sing-box.active")
	if err:=os.WriteFile(pointer,[]byte("0.9.0\n"),0o600);err!=nil{t.Fatal(err)}
	gate:=func(fn func()error)error{return fn()}
	err:=ActivateVerifiedCore(root,"sing-box","1.0.0",asset,gate,func(InstalledCore)error{return os.ErrInvalid})
	if err==nil{t.Fatal("failed health check accepted")}
	got,err:=os.ReadFile(pointer)
	if err!=nil{t.Fatal(err)}
	if string(got)!="0.9.0\n"{t.Fatalf("rollback did not restore old version: %q",got)}
	if err:=ActivateVerifiedCore(root,"sing-box","1.0.0",asset,gate,func(InstalledCore)error{return nil});err!=nil{t.Fatal(err)}
	got,err=os.ReadFile(pointer)
	if err!=nil{t.Fatal(err)}
	if string(got)!="1.0.0\n"{t.Fatalf("successful activation pointer mismatch: %q",got)}
}

func TestActivateVerifiedCoreRequiresDisconnectedGateAndHealthCheck(t *testing.T) {
	asset:=CoreAsset{}
	if err:=ActivateVerifiedCore(t.TempDir(),"sing-box","1.0.0",asset,nil,nil);err==nil{
		t.Fatal("activation without safety gates accepted")
	}
}

func TestRecoverCoreActivationRestoresUncommittedJournal(t *testing.T) {
	root:=t.TempDir()
	active:=filepath.Join(root,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	pointer:=filepath.Join(active,"sing-box.active")
	if err:=os.WriteFile(pointer,[]byte("1.0.0\n"),0o600);err!=nil{t.Fatal(err)}
	journal:=activationJournal{Previous:"0.9.0",Candidate:"1.0.0",HadPrevious:true}
	if err:=writeActivationJournal(filepath.Join(active,"sing-box.pending"),journal);err!=nil{t.Fatal(err)}
	if err:=RecoverCoreActivation(root,"sing-box");err!=nil{t.Fatal(err)}
	got,err:=os.ReadFile(pointer);if err!=nil{t.Fatal(err)}
	if string(got)!="0.9.0\n"{t.Fatalf("crash recovery did not restore old version: %q",got)}
	if _,err:=os.Stat(filepath.Join(active,"sing-box.pending"));!os.IsNotExist(err){t.Fatal("recovered journal was not removed")}
}

func TestRecoverCoreActivationKeepsCommittedJournal(t *testing.T) {
	root:=t.TempDir()
	active:=filepath.Join(root,"active")
	if err:=os.MkdirAll(active,0o700);err!=nil{t.Fatal(err)}
	pointer:=filepath.Join(active,"sing-box.active")
	if err:=os.WriteFile(pointer,[]byte("0.9.0\n"),0o600);err!=nil{t.Fatal(err)}
	journal:=activationJournal{Previous:"0.9.0",Candidate:"1.0.0",HadPrevious:true,Committed:true}
	if err:=writeActivationJournal(filepath.Join(active,"sing-box.pending"),journal);err!=nil{t.Fatal(err)}
	if err:=RecoverCoreActivation(root,"sing-box");err!=nil{t.Fatal(err)}
	got,err:=os.ReadFile(pointer);if err!=nil{t.Fatal(err)}
	if string(got)!="1.0.0\n"{t.Fatalf("committed recovery lost candidate: %q",got)}
}
