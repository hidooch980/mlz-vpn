package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CoreUpdateService performs catalog checks and candidate planning. It never
// extracts, installs, launches, or replaces a core executable.
var coreSequenceWriteMu sync.Mutex

type CoreUpdateService struct {
	ManifestURL      string
	PublicKeyBase64  string
	SequencePath     string
	Platform         string
}

type CoreUpdateCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	Sequence int64 `json:"sequence"`
	Candidates []CoreUpdateCandidate `json:"candidates"`
	manifest *CoreManifest
	previousSequence int64
	fingerprint string
	platform string
	installedVersions map[string]string
}

// Check downloads a bounded signed catalog, validates it, persists its
// monotonic sequence, and plans forward-only updates for known installations.
func (s CoreUpdateService) Check(ctx context.Context, installed map[string]string) (CoreUpdateCheck, error) {
	out := CoreUpdateCheck{CheckedAt: time.Now().UTC(), Candidates: []CoreUpdateCandidate{}}
	if ctx == nil { return out, fmt.Errorf("core update context is nil") }
	if runtime.GOOS != "windows" {
		return out, fmt.Errorf("standalone core update checks are Windows-only")
	}
	if !AllowedDownloadURL(s.ManifestURL) {
		return out, fmt.Errorf("core manifest URL is not allowlisted")
	}
	if strings.TrimSpace(s.PublicKeyBase64) == "" || strings.TrimSpace(s.SequencePath) == "" {
		return out, fmt.Errorf("core update trust configuration is incomplete")
	}
	lock, err := AcquireCoreUpdateLock(ctx, s.SequencePath+".lock")
	if err != nil { return out, fmt.Errorf("acquire core update process lock: %w", err) }
	defer lock.Close()
	platform,platformErr:=currentWindowsCorePlatform()
	if platformErr!=nil{return out,platformErr}
	if s.Platform!=""&&s.Platform!=platform{return out,fmt.Errorf("requested core platform %q does not match this device %q",s.Platform,platform)}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxDownloadRedirects || !AllowedDownloadURL(req.URL.String()) {
			return fmt.Errorf("core manifest redirect rejected")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.ManifestURL, nil)
	if err != nil { return out, err }
	resp, err := client.Do(req)
	if err != nil { return out, err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { return out, fmt.Errorf("core manifest request failed: HTTP %d", resp.StatusCode) }
	const maxManifestBytes = 512 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil { return out, err }
	if len(raw) == 0 || len(raw) > maxManifestBytes { return out, fmt.Errorf("core manifest size is invalid") }
	manifest, err := DecodeCoreManifest(raw)
	if err != nil { return out, err }
	state, err := readCoreSequenceState(s.SequencePath)
	if err != nil { return out, err }
	fingerprint,err:=coreManifestFingerprint(manifest)
	if err!=nil{return out,err}
	verifySequence:=state.Sequence
	if manifest.Sequence==state.Sequence {
		if state.ManifestSHA256=="" { return out,fmt.Errorf("legacy sequence state has no catalog fingerprint; a newer signed sequence is required") }
		if !strings.EqualFold(state.ManifestSHA256,fingerprint) { return out,fmt.Errorf("catalog sequence was replayed with different signed content") }
		verifySequence=state.Sequence-1
	}
	if err := VerifyCoreManifest(s.PublicKeyBase64, manifest, out.CheckedAt, verifySequence); err != nil { return out, err }
	candidates, err := PlanCoreUpdates(manifest, platform, installed)
	if err != nil { return out, err }
	if manifest.Sequence>state.Sequence {
		if err := writeCoreSequence(s.SequencePath, manifest.Sequence,fingerprint); err != nil { return out, err }
	}
	out.Sequence = manifest.Sequence
	out.Candidates = candidates
	out.manifest = manifest
	out.previousSequence = verifySequence
	out.fingerprint = fingerprint
	out.platform = platform
	out.installedVersions = make(map[string]string,len(installed))
	for name,version:=range installed { out.installedVersions[name]=version }
	return out, nil
}

type coreSequenceState struct {
	Sequence int64 `json:"sequence"`
	ManifestSHA256 string `json:"manifest_sha256,omitempty"`
}

func coreManifestFingerprint(manifest *CoreManifest)(string,error) {
	canonical,err:=CanonicalCoreManifestBytes(manifest)
	if err!=nil{return "",err}
	fingerprintInput:=append(canonical,0)
	fingerprintInput=append(fingerprintInput,[]byte(manifest.Signature)...)
	sum:=sha256.Sum256(fingerprintInput)
	return hex.EncodeToString(sum[:]),nil
}

func (s CoreUpdateService) validateAcceptedCheck(check CoreUpdateCheck) error {
	if strings.TrimSpace(s.SequencePath)==""||strings.TrimSpace(s.PublicKeyBase64)==""{return fmt.Errorf("core update trust configuration is incomplete")}
	if check.manifest==nil||check.Sequence<=0||check.fingerprint==""||check.manifest.Sequence!=check.Sequence {
		return fmt.Errorf("update check does not contain a verified catalog")
	}
	state,err:=readCoreSequenceState(s.SequencePath)
	if err!=nil{return err}
	if state.Sequence!=check.Sequence||!strings.EqualFold(state.ManifestSHA256,check.fingerprint) {
		return fmt.Errorf("update check is stale; a newer or different catalog has been accepted")
	}
	fingerprint,err:=coreManifestFingerprint(check.manifest)
	if err!=nil{return err}
	if !strings.EqualFold(fingerprint,check.fingerprint){return fmt.Errorf("verified catalog was modified after checking")}
	return nil
}

func (s CoreUpdateService) candidateFromCheck(check CoreUpdateCheck,component,version string)(CoreUpdateCandidate,error) {
	if err:=s.validateAcceptedCheck(check);err!=nil{return CoreUpdateCandidate{},err}
	if check.platform==""||check.platform!=s.Platform&&s.Platform!=""{return CoreUpdateCandidate{},fmt.Errorf("update check platform is inconsistent")}
	planned,err:=PlanCoreUpdates(check.manifest,check.platform,check.installedVersions)
	if err!=nil{return CoreUpdateCandidate{},err}
	for _,candidate:=range planned {
		if candidate.Component==component&&candidate.Version==version{return candidate,nil}
	}
	return CoreUpdateCandidate{},fmt.Errorf("requested candidate is not part of this verified forward-update plan")
}

// DownloadCandidate downloads only a candidate returned by this service's
// accepted signed catalog. Revalidation prevents stale checks and catalog swaps.
func (s CoreUpdateService) DownloadCandidate(ctx context.Context,check CoreUpdateCheck,component,version,destPath string,localProxyPort int) error {
	if ctx==nil{return fmt.Errorf("download context is nil")}
	if strings.TrimSpace(s.SequencePath)==""{return fmt.Errorf("sequence state path is empty")}
	lock,err:=AcquireCoreUpdateLock(ctx,s.SequencePath+".lock");if err!=nil{return err};defer lock.Close()
	candidate,err:=s.candidateFromCheck(check,component,version);if err!=nil{return err}
	return downloadCoreAssetFromManifest(ctx,check.manifest,s.PublicKeyBase64,time.Now().UTC(),check.previousSequence,component,version,candidate.Platform,destPath,localProxyPort)
}

// ExtractCandidate extracts only the exact signed v2 inventory for a candidate
// that remains the currently accepted catalog.
func (s CoreUpdateService) ExtractCandidate(check CoreUpdateCheck,component,version,archivePath,destDir string) error {
	if strings.TrimSpace(s.SequencePath)==""{return fmt.Errorf("sequence state path is empty")}
	lockCtx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	lock,err:=AcquireCoreUpdateLock(lockCtx,s.SequencePath+".lock");if err!=nil{return err};defer lock.Close()
	candidate,err:=s.candidateFromCheck(check,component,version);if err!=nil{return err}
	return extractCoreArchiveFromManifest(archivePath,destDir,check.manifest,s.PublicKeyBase64,time.Now().UTC(),check.previousSequence,component,version,candidate.Platform)
}

// ActivateCandidate switches only a previously checked and extracted sing-box
// or xray candidate. The gate and health check remain mandatory caller inputs.
func (s CoreUpdateService) ActivateCandidate(root string,check CoreUpdateCheck,component,version string,gate ActivationGate,health CoreHealthCheck) error {
	if strings.TrimSpace(s.SequencePath)==""{return fmt.Errorf("sequence state path is empty")}
	lockCtx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	lock,err:=AcquireCoreUpdateLock(lockCtx,s.SequencePath+".lock");if err!=nil{return err};defer lock.Close()
	if _,err:=s.candidateFromCheck(check,component,version);err!=nil{return err}
	return activateCoreFromManifest(root,component,version,check.manifest,s.PublicKeyBase64,time.Now().UTC(),check.previousSequence,gate,health)
}

func readCoreSequenceState(path string)(coreSequenceState,error) {
	raw,err:=readProtectedRegularFile(path,256)
	if os.IsNotExist(err){return coreSequenceState{},nil}
	if err!=nil{return coreSequenceState{},err}
	trimmed:=strings.TrimSpace(string(raw))
	if trimmed==""{return coreSequenceState{},fmt.Errorf("stored core manifest sequence is invalid")}
	if trimmed[0]>='0'&&trimmed[0]<='9' {
		n,parseErr:=strconv.ParseInt(trimmed,10,64)
		if parseErr!=nil||n<0{return coreSequenceState{},fmt.Errorf("stored legacy core manifest sequence is invalid")}
		return coreSequenceState{Sequence:n},nil
	}
	if err:=rejectDuplicateJSONKeys(raw);err!=nil{return coreSequenceState{},err}
	var state coreSequenceState
	decoder:=json.NewDecoder(strings.NewReader(trimmed));decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&state);err!=nil{return coreSequenceState{},fmt.Errorf("stored core sequence state is corrupt: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF{return coreSequenceState{},fmt.Errorf("stored core sequence state has trailing data")}
	if state.Sequence<0||(state.ManifestSHA256!=""&&!validSHA256Hex(state.ManifestSHA256))||(state.Sequence>0&&state.ManifestSHA256==""){return coreSequenceState{},fmt.Errorf("stored core sequence state is invalid")}
	return state,nil
}

func readCoreSequence(path string)(int64,error) {
	state,err:=readCoreSequenceState(path)
	return state.Sequence,err
}

func writeCoreSequence(path string,sequence int64,fingerprint string) error {
	coreSequenceWriteMu.Lock()
	defer coreSequenceWriteMu.Unlock()
	if sequence<=0||!validSHA256Hex(fingerprint){return fmt.Errorf("invalid core manifest sequence or fingerprint")}
	current,err:=readCoreSequenceState(path)
	if err!=nil{return err}
	if sequence<=current.Sequence{return fmt.Errorf("core manifest sequence must increase: current=%d proposed=%d",current.Sequence,sequence)}
	dir:=filepath.Dir(path)
	if err:=os.MkdirAll(dir,0o700);err!=nil{return err}
	if err:=verifyRealDirectoryPath(dir);err!=nil{return fmt.Errorf("sequence state directory is not protected: %w",err)}
	raw,err:=json.Marshal(coreSequenceState{Sequence:sequence,ManifestSHA256:fingerprint})
	if err!=nil{return err}
	f,err:=os.CreateTemp(dir,".core-sequence-*.tmp")
	if err!=nil{return err}
	tmp:=f.Name();defer os.Remove(tmp)
	if err:=f.Chmod(0o600);err!=nil{f.Close();return err}
	if _,err:=f.Write(raw);err!=nil{f.Close();return err}
	if err:=f.Sync();err!=nil{f.Close();return err}
	if err:=f.Close();err!=nil{return err}
	return atomicReplaceFile(tmp,path)
}


// Run checks immediately and then at the requested interval (default: six hours).
// The inventory callback must report versions read from trusted installed binaries;
// onCheck receives recommendations only. This loop never downloads or activates.
func (s CoreUpdateService) Run(ctx context.Context, interval time.Duration, installed func() map[string]string, onCheck func(CoreUpdateCheck, error)) {
	if ctx==nil {
		if onCheck!=nil { onCheck(CoreUpdateCheck{CheckedAt:time.Now().UTC(),Candidates:[]CoreUpdateCandidate{}},fmt.Errorf("core update context is nil")) }
		return
	}
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	check := func() {
		var versions map[string]string
		if installed != nil {
			versions = installed()
		}
		result, err := s.Check(ctx, versions)
		if onCheck != nil {
			onCheck(result, err)
		}
	}
	check()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}
