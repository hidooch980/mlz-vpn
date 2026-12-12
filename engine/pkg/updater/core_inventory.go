package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// InstalledCore describes a release whose exact files match a verified signed
// manifest inventory. Version is trusted only when the caller verified the
// manifest signature before passing its release metadata.
type InstalledCore struct {
	Version string `json:"version"`
	EntryPoint string `json:"entry_point"`
	EntryPointPath string `json:"entry_point_path"`
}

// VerifyInstalledCoreRelease verifies every signed member without executing it.
// The root must be a protected install directory; symlinks and non-regular files
// are rejected. The version argument must come from a verified signed catalog.
func VerifyInstalledCoreRelease(root, version string, asset CoreAsset) (InstalledCore, error) {
	if strings.TrimSpace(version) == "" { return InstalledCore{}, fmt.Errorf("trusted release version is required") }
	if err := validateCoreArchiveInventory(asset); err != nil { return InstalledCore{}, err }
	if strings.TrimSpace(root) == "" { return InstalledCore{}, fmt.Errorf("installed core root is empty") }
	absRoot, err := filepath.Abs(root)
	if err != nil { return InstalledCore{}, err }
	rootInfo, err := os.Lstat(absRoot)
	if err != nil { return InstalledCore{}, err }
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 { return InstalledCore{}, fmt.Errorf("installed core root must be a real directory") }
	for _, member := range asset.Files {
		target := filepath.Join(absRoot, filepath.FromSlash(member.Path))
		rel, err := filepath.Rel(absRoot, target)
		if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." {
			return InstalledCore{}, fmt.Errorf("installed member escapes protected root")
		}
		if err := rejectSymlinkParents(absRoot, filepath.FromSlash(member.Path)); err != nil { return InstalledCore{}, err }
		info, err := os.Lstat(target)
		if err != nil { return InstalledCore{}, fmt.Errorf("installed member %q unavailable: %w", member.Path, err) }
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != member.Size {
			return InstalledCore{}, fmt.Errorf("installed member %q has unexpected type or size", member.Path)
		}
		f, err := os.Open(target)
		if err != nil { return InstalledCore{}, err }
		h := sha256.New()
		n, copyErr := io.Copy(h, io.LimitReader(f, member.Size+1))
		closeErr := f.Close()
		if copyErr != nil { return InstalledCore{}, copyErr }
		if closeErr != nil { return InstalledCore{}, closeErr }
		if n != member.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), member.SHA256) {
			return InstalledCore{}, fmt.Errorf("installed member %q failed signed digest verification", member.Path)
		}
	}
	return InstalledCore{Version:version,EntryPoint:asset.EntryPoint,EntryPointPath:filepath.Join(absRoot,filepath.FromSlash(asset.EntryPoint))}, nil
}

func rejectSymlinkParents(root, relative string) error {
	parts := strings.Split(relative, string(os.PathSeparator))
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil { return err }
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("installed core parent path is not a real directory")
		}
	}
	return nil
}
