package updater

import (
	"context"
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
	CheckedAt  time.Time            `json:"checked_at"`
	Sequence   int64                `json:"sequence"`
	Candidates []CoreUpdateCandidate `json:"candidates"`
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
	last, err := readCoreSequence(s.SequencePath)
	if err != nil { return out, err }
	if err := VerifyCoreManifest(s.PublicKeyBase64, manifest, out.CheckedAt, last); err != nil { return out, err }
	candidates, err := PlanCoreUpdates(manifest, platform, installed)
	if err != nil { return out, err }
	if err := writeCoreSequence(s.SequencePath, manifest.Sequence); err != nil { return out, err }
	out.Sequence = manifest.Sequence
	out.Candidates = candidates
	return out, nil
}

func readCoreSequence(path string) (int64, error) {
	b,err:=readProtectedRegularFile(path,32)
	if os.IsNotExist(err){return 0,nil}
	if err!=nil{return 0,err}
	n,err:=strconv.ParseInt(strings.TrimSpace(string(b)),10,64)
	if err!=nil||n<0{return 0,fmt.Errorf("stored core manifest sequence is invalid")}
	return n,nil
}

func writeCoreSequence(path string, sequence int64) error {
	coreSequenceWriteMu.Lock()
	defer coreSequenceWriteMu.Unlock()
	if sequence <= 0 { return fmt.Errorf("invalid core manifest sequence") }
	current, err := readCoreSequence(path)
	if err != nil { return err }
	if sequence <= current { return fmt.Errorf("core manifest sequence must increase: current=%d proposed=%d", current, sequence) }
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil { return err }
	if err:=verifyRealDirectoryPath(dir);err!=nil{return fmt.Errorf("sequence state directory is not protected: %w",err)}
	f, err := os.CreateTemp(dir, ".core-sequence-*.tmp")
	if err != nil { return err }
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil { f.Close(); return err }
	if _, err := fmt.Fprintf(f, "%d\n", sequence); err != nil { f.Close(); return err }
	if err := f.Sync(); err != nil { f.Close(); return err }
	if err := f.Close(); err != nil { return err }
	return atomicReplaceFile(tmp, path)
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
