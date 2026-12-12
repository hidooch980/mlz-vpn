package cores

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

// InstallDir returns the directory of the running executable with symlinks
// resolved. The Windows installer targets Program Files and explicitly applies
// restrictive ACLs to cores/ and active/. This function does not independently
// verify those ACLs; deployments that bypass the installer must enforce them.
func InstallDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

// NewElevatedDesktopRunner returns a runner for the UAC-elevated TUN engine.
// Unlike NewDesktopRunner it never resolves cores from PATH or from per-user
// cache directories: only installDir/cores and installDir are searched. When an active-version pointer exists, its signed entry-point digest is checked
// before every launch. Legacy bundled binaries use the build-time embedded digest
// supplied through -ldflags -X. Elevated mode never uses PATH or per-user files.
func NewElevatedDesktopRunner(installDir, configDir string, expectedSHA256 map[string]string) *DesktopRunner {
	hashes := make(map[string]string, len(expectedSHA256))
	for k, v := range expectedSHA256 {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			hashes[k] = v
		}
	}
	return &DesktopRunner{
		configDir:      configDir,
		elevated:       true,
		installDir:     installDir,
		expectedSHA256: hashes,
	}
}

func coreExeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func (r *DesktopRunner) resolveTrustedCoreBinary(base string) (string, error) {
	name := coreExeName(base)
	if base != "sing-box" && base != "xray" { return "", fmt.Errorf("unsupported elevated core component %q",base) }
	active, hasActive, err := updater.ReadActiveCorePointer(r.installDir,base)
	if err != nil { return "", fmt.Errorf("refusing unsafe active core pointer: %w",err) }
	candidates := make([]string,0,3)
	if hasActive {
		if !strings.EqualFold(filepath.Base(filepath.FromSlash(active.EntryPoint)),name) { return "",fmt.Errorf("active entry point does not match %s",base) }
		candidates = append(candidates,filepath.Join(r.installDir,"cores",base,active.Version,filepath.FromSlash(active.EntryPoint)))
	} else { candidates = append(candidates,filepath.Join(r.installDir,"cores",name),filepath.Join(r.installDir,name)) }
	for _, p := range candidates {
		info, statErr := os.Lstat(p)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { continue }
		want := r.expectedSHA256[base]
		if hasActive { want = strings.ToLower(active.SHA256) }
		if want != "" { if err := verifyFileSHA256(p,want); err != nil { return "",fmt.Errorf("refusing to launch %s elevated: %w",p,err) } }
		return p,nil
	}
	if hasActive { return "",fmt.Errorf("active %s core version %q is missing or not a regular file; refusing legacy fallback",base,active.Version) }
	return "",fmt.Errorf("core binary %q not found in install dir %s (elevated mode never uses PATH or per-user directories)",name,r.installDir)
}

func verifyFileSHA256(path, want string) error {
	if len(want) != sha256.Size*2 {
		return fmt.Errorf("SHA-256 for %s is malformed", filepath.Base(path))
	}
	if _, err := hex.DecodeString(want); err != nil {
		return fmt.Errorf("SHA-256 for %s is malformed", filepath.Base(path))
	}
	pathInfo,err:=os.Lstat(path)
	if err!=nil{return err}
	if !pathInfo.Mode().IsRegular()||pathInfo.Mode()&os.ModeSymlink!=0{return fmt.Errorf("core executable is not a regular file")}
	f, err := os.Open(path)
	if err != nil { return err }
	defer f.Close()
	openedInfo,err:=f.Stat()
	if err!=nil{return err}
	if !openedInfo.Mode().IsRegular()||!os.SameFile(pathInfo,openedInfo){return fmt.Errorf("core executable changed while opening")}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil { return err }
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("SHA-256 mismatch: got %s want %s", got, want)
	}
	return nil
}
