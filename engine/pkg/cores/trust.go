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
)

// InstallDir returns the directory of the running executable with symlinks
// resolved. For a per-machine Windows install this is under Program Files and
// is writable only by administrators, so it is the only place an elevated
// engine loads executables from.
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
// cache directories: only installDir/cores and installDir are searched. When
// expectedSHA256 holds a digest for a core ("sing-box", "xray"), the binary is
// hashed before every launch and refused on mismatch. Digests are embedded at
// release build time via -ldflags -X; dev builds without them still get the
// location restriction.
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
	for _, p := range []string{
		filepath.Join(r.installDir, "cores", name),
		filepath.Join(r.installDir, name),
	} {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		if want := r.expectedSHA256[base]; want != "" {
			if err := verifyFileSHA256(p, want); err != nil {
				return "", fmt.Errorf("refusing to launch %s elevated: %w", p, err)
			}
		}
		return p, nil
	}
	return "", fmt.Errorf("core binary %q not found in install dir %s (elevated mode never uses PATH or per-user directories)", name, r.installDir)
}

func verifyFileSHA256(path, want string) error {
	if len(want) != sha256.Size*2 {
		return fmt.Errorf("embedded SHA-256 for %s is malformed", filepath.Base(path))
	}
	if _, err := hex.DecodeString(want); err != nil {
		return fmt.Errorf("embedded SHA-256 for %s is malformed", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("SHA-256 mismatch: got %s want %s", got, want)
	}
	return nil
}
