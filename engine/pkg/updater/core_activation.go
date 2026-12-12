package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

type ActivationGate func(fn func() error) error
type CoreHealthCheck func(installed InstalledCore) error

type ActiveCorePointer struct {
	Version string `json:"version"`
	EntryPoint string `json:"entry_point"`
	SHA256 string `json:"sha256"`
}

func validCoreComponent(component string) bool {
	switch component {
	case "sing-box","xray","dnstt-client","tor","lyrebird","psiphon":
		return true
	default:
		return false
	}
}

func validVersionToken(version string) bool {
	if version==""||len(version)>64||strings.HasSuffix(version,".")||strings.Contains(version,".."){return false}
	for _,r:=range version {
		if !(r>='a'&&r<='z')&&!(r>='A'&&r<='Z')&&!(r>='0'&&r<='9')&&r!='.'&&r!='-'&&r!='+'&&r!='_' { return false }
	}
	device:=strings.ToUpper(strings.SplitN(version,".",2)[0])
	if device=="CON"||device=="PRN"||device=="AUX"||device=="NUL"||(device>="COM1"&&device<="COM9")||(device>="LPT1"&&device<="LPT9"){return false}
	return version!="."&&version!=".."
}

func currentWindowsCorePlatform() (string,error) {
	if runtime.GOOS!="windows"{return "",fmt.Errorf("standalone core assets are Windows-only")}
	switch runtime.GOARCH {
	case "amd64": return "windows_amd64",nil
	case "arm64": return "windows_arm64",nil
	default: return "",fmt.Errorf("unsupported Windows core architecture %q",runtime.GOARCH)
	}
}

func validActivatableCoreComponent(component string) bool {
	return component == "sing-box" || component == "xray"
}

func validateActivePointerForComponent(component string,pointer ActiveCorePointer) error {
	if !validActivatableCoreComponent(component) { return fmt.Errorf("unsupported active core component") }
	if err:=validateActivePointer(pointer);err!=nil{return err}
	parts:=strings.Split(pointer.EntryPoint,"/")
	if !strings.EqualFold(parts[len(parts)-1],component+".exe") {
		return fmt.Errorf("active entry point does not match component %q",component)
	}
	return nil
}

func validateActivePointer(pointer ActiveCorePointer) error {
	if !validVersionToken(pointer.Version) || !validArchiveMemberPath(pointer.EntryPoint) || !validSHA256Hex(pointer.SHA256) {
		return fmt.Errorf("active core pointer metadata is invalid")
	}
	return nil
}

func activateCoreFromManifest(root,component,version string,manifest *CoreManifest,publicKey string,now time.Time,lastSequence int64,gate ActivationGate,health CoreHealthCheck) error {
	platform,platformErr:=currentWindowsCorePlatform()
	if platformErr!=nil{return platformErr}
	asset,err:=verifiedCoreAssetFromManifest(manifest,publicKey,now,lastSequence,component,version,platform)
	if err!=nil{return err}
	return activateCoreFromVerifiedAsset(root,component,version,asset,gate,health)
}

func verifiedCoreAssetFromManifest(manifest *CoreManifest,publicKey string,now time.Time,lastSequence int64,component,version,platform string)(CoreAsset,error) {
	if manifest==nil||manifest.Schema!=CoreManifestSchemaV2{return CoreAsset{},fmt.Errorf("activation and extraction require a signed v2 catalog")}
	if !validCoreComponent(component)||!validVersionToken(version){return CoreAsset{},fmt.Errorf("invalid component or version")}
	if platform!="windows_amd64"&&platform!="windows_arm64"{return CoreAsset{},fmt.Errorf("unsupported core platform")}
	if now.IsZero(){now=time.Now().UTC()}
	if err:=VerifyCoreManifest(publicKey,manifest,now,lastSequence);err!=nil{return CoreAsset{},err}
	release,ok:=manifest.Components[component]
	if !ok||release.Version!=version{return CoreAsset{},fmt.Errorf("requested core release is not present in the verified catalog")}
	asset,ok:=release.Platforms[platform]
	if !ok{return CoreAsset{},fmt.Errorf("verified catalog has no asset for %s",platform)}
	return asset,nil
}

func activateCoreFromVerifiedAsset(root, component, version string, asset CoreAsset, gate ActivationGate, health CoreHealthCheck) error {
	if gate == nil || health == nil { return fmt.Errorf("activation requires a disconnected-state gate and health check") }
	if strings.TrimSpace(root)=="" || !validActivatableCoreComponent(component) || !validVersionToken(version) {
		return fmt.Errorf("invalid activation root, component, or version")
	}
	return runActivationGate(gate,func() error {
		lockCtx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
		lock,err:=AcquireCoreUpdateLock(lockCtx,filepath.Join(root,".activation.lock"))
		if err!=nil{return fmt.Errorf("acquire activation lock: %w",err)}
		defer lock.Close()
		coreRoot:=filepath.Join(root,"cores",component,version)
		installed,err:=VerifyInstalledCoreRelease(coreRoot,version,asset)
		if err!=nil{return fmt.Errorf("candidate inventory verification failed: %w",err)}
		candidate:=ActiveCorePointer{Version:version,EntryPoint:asset.EntryPoint}
		for _,member:=range asset.Files { if member.Path==asset.EntryPoint { candidate.SHA256=member.SHA256; break } }
		if err:=validateActivePointerForComponent(component,candidate);err!=nil{return err}
		activeDir:=filepath.Join(root,"active")
		if err:=os.MkdirAll(activeDir,0o700);err!=nil{return err}
		if err:=verifyRealDirectoryPath(activeDir);err!=nil{return fmt.Errorf("active pointer directory is not a protected real directory: %w",err)}
		pointerPath:=filepath.Join(activeDir,component+".active")
		journalPath:=filepath.Join(activeDir,component+".pending")
		if _,err:=os.Lstat(journalPath);err==nil{return fmt.Errorf("unrecovered activation journal exists; recover before starting another activation")} else if !os.IsNotExist(err){return err}
		previous,hadPrevious,err:=readActivePointer(pointerPath);if err!=nil{return err}
		if hadPrevious { if err:=validateActivePointerForComponent(component,previous);err!=nil{return err} }
		journal:=activationJournal{Previous:previous,Candidate:candidate,HadPrevious:hadPrevious}
		if err:=writeActivationJournal(journalPath,journal);err!=nil{return err}
		if err:=writeActivePointer(pointerPath,candidate);err!=nil{return err}
		if err:=health(installed);err!=nil{
			if hadPrevious { if rollbackErr:=writeActivePointer(pointerPath,previous);rollbackErr!=nil{return fmt.Errorf("health check failed (%v) and rollback failed (%w)",err,rollbackErr)} } else if removeErr:=os.Remove(pointerPath);removeErr!=nil&&!os.IsNotExist(removeErr){return fmt.Errorf("health check failed (%v) and pointer cleanup failed (%w)",err,removeErr)}
			return fmt.Errorf("candidate health check failed; previous version restored: %w",err)
		}
		journal.Committed=true
		if err:=writeActivationJournal(journalPath,journal);err!=nil{
			var rollbackErr error
			if hadPrevious { rollbackErr=writeActivePointer(pointerPath,previous) } else { rollbackErr=os.Remove(pointerPath); if os.IsNotExist(rollbackErr){rollbackErr=nil} }
			if rollbackErr!=nil{return fmt.Errorf("commit journal failed (%v) and active pointer rollback failed (%w)",err,rollbackErr)}
			return fmt.Errorf("commit journal failed; previous active version restored: %w",err)
		}
		if err:=os.Remove(journalPath);err!=nil&&!os.IsNotExist(err){return fmt.Errorf("activation committed but journal cleanup failed: %w",err)}
		return nil
	})
}

func runActivationGate(gate ActivationGate,transaction func()error) error {
	if gate==nil||transaction==nil{return fmt.Errorf("activation gate and transaction are required")}
	var state atomic.Int32 // 0=pending, 1=running, 2=finished, 3=closed without invocation
	var duplicate atomic.Bool
	done:=make(chan error,1)
	gateErr:=gate(func()error{
		if !state.CompareAndSwap(0,1){duplicate.Store(true);return fmt.Errorf("activation gate invoked transaction more than once or after return")}
		err:=transaction()
		state.Store(2)
		done<-err
		return err
	})
	if state.CompareAndSwap(0,3){return fmt.Errorf("activation gate returned without executing the transaction")}
	if state.Load()==1 {
		// A gate may synchronously wait for another goroutine; do not return
		// while a delayed callback could still mutate the active pointer.
		<-done
	}
	transactionErr:=<-done
	if duplicate.Load(){return fmt.Errorf("activation gate invoked transaction more than once")}
	if transactionErr!=nil{return transactionErr}
	return gateErr
}

type activationJournal struct {
	Previous ActiveCorePointer `json:"previous"`
	Candidate ActiveCorePointer `json:"candidate"`
	HadPrevious bool `json:"had_previous"`
	Committed bool `json:"committed"`
}

func writeActivationJournal(path string,journal activationJournal) error {
	raw,err:=json.Marshal(journal);if err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(path),".activation-journal-*.tmp");if err!=nil{return err}
	tmp:=f.Name();defer os.Remove(tmp)
	if err:=f.Chmod(0o600);err!=nil{f.Close();return err}
	if _,err:=f.Write(raw);err!=nil{f.Close();return err}
	if err:=f.Sync();err!=nil{f.Close();return err}
	if err:=f.Close();err!=nil{return err}
	return atomicReplaceFile(tmp,path)
}

func readProtectedRegularFile(path string,maxBytes int64)([]byte,error) {
	info,err:=os.Lstat(path)
	if err!=nil{return nil,err}
	if !info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0||info.Size()<0||info.Size()>maxBytes {
		return nil,fmt.Errorf("protected state path is not a bounded regular file")
	}
	f,err:=os.Open(path);if err!=nil{return nil,err}
	openedInfo,statErr:=f.Stat()
	if statErr!=nil{f.Close();return nil,statErr}
	if !openedInfo.Mode().IsRegular()||!os.SameFile(info,openedInfo){f.Close();return nil,fmt.Errorf("protected state file changed while opening")}
	raw,readErr:=io.ReadAll(io.LimitReader(f,maxBytes+1))
	closeErr:=f.Close()
	if readErr!=nil{return nil,readErr}
	if closeErr!=nil{return nil,closeErr}
	if int64(len(raw))!=info.Size()||int64(len(raw))>maxBytes{return nil,fmt.Errorf("protected state file changed or exceeded its size limit")}
	return raw,nil
}

func readActivePointer(path string)(ActiveCorePointer,bool,error){
	raw,err:=readProtectedRegularFile(path,512)
	if os.IsNotExist(err){return ActiveCorePointer{},false,nil}
	if err!=nil{return ActiveCorePointer{},false,err}
	if err:=rejectDuplicateJSONKeys(raw);err!=nil{return ActiveCorePointer{},false,err}
	var pointer ActiveCorePointer
	decoder:=json.NewDecoder(strings.NewReader(string(raw)));decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&pointer);err!=nil{return ActiveCorePointer{},false,fmt.Errorf("active pointer is malformed: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF{return ActiveCorePointer{},false,fmt.Errorf("active pointer contains trailing data")}
	if err:=validateActivePointer(pointer);err!=nil{return ActiveCorePointer{},false,err}
	return pointer,true,nil
}

func writeActivePointer(path string,pointer ActiveCorePointer)error{
	if err:=validateActivePointer(pointer);err!=nil{return err}
	raw,err:=json.Marshal(pointer);if err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(path),".active-*.tmp");if err!=nil{return err}
	tmp:=f.Name();defer os.Remove(tmp)
	if err:=f.Chmod(0o600);err!=nil{f.Close();return err}
	if _,err:=f.Write(raw);err!=nil{f.Close();return err}
	if err:=f.Sync();err!=nil{f.Close();return err}
	if err:=f.Close();err!=nil{return err}
	return atomicReplaceFile(tmp,path)
}

func ReadActiveCorePointer(root,component string)(ActiveCorePointer,bool,error){
	if strings.TrimSpace(root)==""||!validActivatableCoreComponent(component){return ActiveCorePointer{},false,fmt.Errorf("invalid active core root or component")}
	activeDir:=filepath.Join(root,"active")
	if err:=verifyRealDirectoryPath(activeDir);err!=nil{
		if os.IsNotExist(err){return ActiveCorePointer{},false,nil}
		return ActiveCorePointer{},false,fmt.Errorf("active core directory is not a real directory: %w",err)
	}
	pointer,ok,err:=readActivePointer(filepath.Join(activeDir,component+".active"))
	if err!=nil||!ok{return ActiveCorePointer{},ok,err}
	if err:=validateActivePointerForComponent(component,pointer);err!=nil{return ActiveCorePointer{},false,err}
	return pointer,true,nil
}

func ReadActiveCoreVersion(root,component string)(string,bool,error){
	pointer,ok,err:=ReadActiveCorePointer(root,component)
	if err!=nil||!ok{return "",ok,err}
	return pointer.Version,true,nil
}

func RecoverCoreActivation(root,component string)error{
	if strings.TrimSpace(root)==""||!validActivatableCoreComponent(component){return fmt.Errorf("invalid activation root or component")}
	lockCtx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	lock,err:=AcquireCoreUpdateLock(lockCtx,filepath.Join(root,".activation.lock"));if err!=nil{return err};defer lock.Close()
	activeDir:=filepath.Join(root,"active")
	if err:=verifyRealDirectoryPath(activeDir);err!=nil{
		if os.IsNotExist(err){return nil}
		return fmt.Errorf("activation directory is not a real directory: %w",err)
	}
	journalPath:=filepath.Join(activeDir,component+".pending")
	raw,err:=readProtectedRegularFile(journalPath,2048)
	if os.IsNotExist(err){return nil}
	if err!=nil{return err}
	if err:=rejectDuplicateJSONKeys(raw);err!=nil{return fmt.Errorf("activation journal contains ambiguous JSON: %w",err)}
	var journal activationJournal
	decoder:=json.NewDecoder(strings.NewReader(string(raw)));decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&journal);err!=nil{return fmt.Errorf("activation journal is corrupt: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF{return fmt.Errorf("activation journal has trailing data")}
	if err:=validateActivePointerForComponent(component,journal.Candidate);err!=nil{return fmt.Errorf("invalid candidate in activation journal: %w",err)}
	if journal.HadPrevious{if err:=validateActivePointerForComponent(component,journal.Previous);err!=nil{return fmt.Errorf("invalid previous pointer in activation journal: %w",err)}}
	pointerPath:=filepath.Join(activeDir,component+".active")
	if journal.Committed{if err:=writeActivePointer(pointerPath,journal.Candidate);err!=nil{return err}} else if journal.HadPrevious{if err:=writeActivePointer(pointerPath,journal.Previous);err!=nil{return err}} else {if err:=os.Remove(pointerPath);err!=nil&&!os.IsNotExist(err){return err}}
	return os.Remove(journalPath)
}
