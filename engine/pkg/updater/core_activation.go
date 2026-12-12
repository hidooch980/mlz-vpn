package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ActivationGate must serialize against connect/disconnect and invoke fn only
// while the VPN is guaranteed disconnected for the complete transaction.
type ActivationGate func(fn func() error) error

// CoreHealthCheck must verify that the staged entry point can initialize and
// report a healthy state without taking ownership of the user's active tunnel.
type CoreHealthCheck func(installed InstalledCore) error

// ActivateVerifiedCore switches a protected active-version pointer, verifies
// the candidate inventory before the switch, runs a caller-supplied health
// check, and restores the previous pointer on failure. It never replaces a
// running executable in place. Runtime launchers must explicitly consume the
// active pointer before this API can be enabled in production.
func ActivateVerifiedCore(root, component, version string, asset CoreAsset, gate ActivationGate, health CoreHealthCheck) error {
	if gate == nil || health == nil {
		return fmt.Errorf("activation requires a disconnected-state gate and health check")
	}
	if !validCoreComponent(component) || !validVersionToken(version) {
		return fmt.Errorf("invalid core component or version")
	}
	return gate(func() error {
		lockCtx, cancel := context.WithTimeout(context.Background(),30*time.Second)
		defer cancel()
		lock, err := AcquireCoreUpdateLock(lockCtx, filepath.Join(root, ".activation.lock"))
		if err != nil { return fmt.Errorf("acquire activation lock: %w", err) }
		defer lock.Close()
		coreRoot := filepath.Join(root, "cores", component, version)
		installed, err := VerifyInstalledCoreRelease(coreRoot, version, asset)
		if err != nil { return fmt.Errorf("candidate inventory verification failed: %w", err) }
		activeDir := filepath.Join(root, "active")
		if err := os.MkdirAll(activeDir,0o700); err != nil { return err }
		info, err := os.Lstat(activeDir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("active pointer directory is not protected real directory")
		}
		pointer := filepath.Join(activeDir,component+".active")
		journalPath := filepath.Join(activeDir,component+".pending")
		if _, err := os.Lstat(journalPath); err == nil {
			return fmt.Errorf("unrecovered activation journal exists; recover before starting another activation")
		} else if !os.IsNotExist(err) { return err }
		previous, hadPrevious, err := readActiveVersion(pointer)
		if err != nil { return err }
		journal := activationJournal{Previous:previous, Candidate:version, HadPrevious:hadPrevious}
		if err := writeActivationJournal(journalPath,journal); err != nil { return err }
		if err := writeActiveVersion(pointer,version); err != nil { return err }
		if err := health(installed); err != nil {
			if hadPrevious {
				if rollbackErr := writeActiveVersion(pointer,previous); rollbackErr != nil {
					return fmt.Errorf("health check failed (%v) and rollback failed (%w)",err,rollbackErr)
				}
			} else if removeErr := os.Remove(pointer); removeErr != nil && !os.IsNotExist(removeErr) {
				return fmt.Errorf("health check failed (%v) and pointer cleanup failed (%w)",err,removeErr)
			}
			return fmt.Errorf("candidate health check failed; previous version restored: %w",err)
		}
		journal.Committed = true
		if err := writeActivationJournal(journalPath,journal); err != nil {
			var rollbackErr error
			if hadPrevious { rollbackErr = writeActiveVersion(pointer,previous) } else { rollbackErr = os.Remove(pointer); if os.IsNotExist(rollbackErr) { rollbackErr = nil } }
			if rollbackErr != nil { return fmt.Errorf("commit journal failed (%v) and active pointer rollback failed (%w)",err,rollbackErr) }
			return fmt.Errorf("commit journal failed; previous active version restored: %w",err)
		}
		if err := os.Remove(journalPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("activation committed but journal cleanup failed: %w",err)
		}
		return nil
	})
}

// ReadActiveCoreVersion returns the version selected by a protected active
// pointer. A missing pointer is distinct from a malformed or unsafe pointer.
func ReadActiveCoreVersion(root,component string) (string,bool,error) {
	if strings.TrimSpace(root)=="" || !validCoreComponent(component) {
		return "",false,fmt.Errorf("invalid active core root or component")
	}
	activeDir:=filepath.Join(root,"active")
	info,err:=os.Lstat(activeDir)
	if os.IsNotExist(err){return "",false,nil}
	if err!=nil{return "",false,err}
	if !info.IsDir() || info.Mode()&os.ModeSymlink!=0 {
		return "",false,fmt.Errorf("active core directory is not a real directory")
	}
	return readActiveVersion(filepath.Join(activeDir,component+".active"))
}

func readActiveVersion(pointer string) (string,bool,error) {
	info, err := os.Lstat(pointer)
	if os.IsNotExist(err) { return "",false,nil }
	if err != nil { return "",false,err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 128 {
		return "",false,fmt.Errorf("active version pointer is not a small regular file")
	}
	raw, err := os.ReadFile(pointer)
	if err != nil { return "",false,err }
	version := strings.TrimSpace(string(raw))
	if !validVersionToken(version) { return "",false,fmt.Errorf("active version pointer is malformed") }
	return version,true,nil
}

func writeActiveVersion(pointer,version string) error {
	if !validVersionToken(version) { return fmt.Errorf("invalid active version token") }
	dir := filepath.Dir(pointer)
	f,err := os.CreateTemp(dir,".active-*.tmp")
	if err != nil { return err }
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil { f.Close(); return err }
	if _,err := f.WriteString(version+"\n"); err != nil { f.Close(); return err }
	if err := f.Sync(); err != nil { f.Close(); return err }
	if err := f.Close(); err != nil { return err }
	return atomicReplaceFile(tmp,pointer)
}

func validCoreComponent(component string) bool {
	switch component {
	case "sing-box","xray","dnstt-client","tor","lyrebird","psiphon": return true
	default: return false
	}
}

func validVersionToken(version string) bool {
	if version == "" || len(version)>64 { return false }
	for _,r := range version {
		if !(r>='a'&&r<='z') && !(r>='A'&&r<='Z') && !(r>='0'&&r<='9') && r!='.' && r!='-' && r!='+' && r!='_' { return false }
	}
	return version!="." && version!=".." 
}

type activationJournal struct {
	Previous string
	Candidate string
	HadPrevious bool
	Committed bool
}

func writeActivationJournal(path string,journal activationJournal) error {
	raw,err:=json.Marshal(journal); if err!=nil{return err}
	dir:=filepath.Dir(path)
	f,err:=os.CreateTemp(dir,".activation-journal-*.tmp"); if err!=nil{return err}
	tmp:=f.Name(); defer os.Remove(tmp)
	if err:=f.Chmod(0o600);err!=nil{f.Close();return err}
	if _,err:=f.Write(raw);err!=nil{f.Close();return err}
	if err:=f.Sync();err!=nil{f.Close();return err}
	if err:=f.Close();err!=nil{return err}
	return atomicReplaceFile(tmp,path)
}

// RecoverCoreActivation must run before any core launcher consumes active
// pointers. An uncommitted journal restores the previous pointer; a committed
// journal preserves the candidate. It is idempotent and process-serialized.
func RecoverCoreActivation(root,component string) error {
	if !validCoreComponent(component) || strings.TrimSpace(root)=="" {return fmt.Errorf("invalid core component or root")}
	lockCtx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	lock,err:=AcquireCoreUpdateLock(lockCtx,filepath.Join(root,".activation.lock"))
	if err!=nil{return err}
	defer lock.Close()
	activeDir:=filepath.Join(root,"active")
	activeInfo,activeErr:=os.Lstat(activeDir)
	if os.IsNotExist(activeErr) { return nil }
	if activeErr!=nil { return activeErr }
	if !activeInfo.IsDir() || activeInfo.Mode()&os.ModeSymlink!=0 { return fmt.Errorf("activation directory is not a real directory") }
	journalPath:=filepath.Join(activeDir,component+".pending")
	info,err:=os.Lstat(journalPath)
	if os.IsNotExist(err){return nil}
	if err!=nil{return err}
	if !info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0||info.Size()>1024{return fmt.Errorf("activation journal is not a small regular file")}
	f,err:=os.Open(journalPath);if err!=nil{return err}
	raw,readErr:=io.ReadAll(io.LimitReader(f,1025));closeErr:=f.Close()
	if readErr!=nil{return readErr};if closeErr!=nil{return closeErr}
	if len(raw)>1024{return fmt.Errorf("activation journal exceeds size limit")}
	if err:=rejectDuplicateJSONKeys(raw); err!=nil { return fmt.Errorf("activation journal contains ambiguous JSON: %w",err) }
	var journal activationJournal
	decoder:=json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&journal);err!=nil{return fmt.Errorf("activation journal is corrupt: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF{return fmt.Errorf("activation journal has trailing data")}
	if !validVersionToken(journal.Candidate)||(journal.HadPrevious&&!validVersionToken(journal.Previous)){return fmt.Errorf("activation journal contains invalid version tokens")}
	pointer:=filepath.Join(activeDir,component+".active")
	if journal.Committed {
		if err:=writeActiveVersion(pointer,journal.Candidate);err!=nil{return err}
	} else if journal.HadPrevious {
		if err:=writeActiveVersion(pointer,journal.Previous);err!=nil{return err}
	} else {
		if err:=os.Remove(pointer);err!=nil&&!os.IsNotExist(err){return err}
	}
	return os.Remove(journalPath)
}
