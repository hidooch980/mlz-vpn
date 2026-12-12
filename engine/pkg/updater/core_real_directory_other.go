//go:build !windows

package updater

import (
	"fmt"
	"os"
	"path/filepath"
)

// verifyRealDirectoryPath rejects symlinks in the final path or its parents.
func verifyRealDirectoryPath(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("path is not a real directory")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if filepath.Clean(path) != filepath.Clean(resolved) {
		return fmt.Errorf("path traverses a symbolic link")
	}
	return nil
}
