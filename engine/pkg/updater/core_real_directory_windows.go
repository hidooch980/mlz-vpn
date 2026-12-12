//go:build windows

package updater

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// verifyRealDirectoryPath rejects reparse points in every path component.
// Do not compare EvalSymlinks output with the input path on Windows: valid
// 8.3 short-name aliases can resolve to a different textual path.
func verifyRealDirectoryPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	volume := filepath.VolumeName(abs)
	if volume == "" {
		return fmt.Errorf("directory path has no volume")
	}
	rest := strings.TrimLeft(strings.TrimPrefix(abs, volume), `\\/`)
	current := volume + string(filepath.Separator)
	check := func(candidate string) error {
		ptr, err := windows.UTF16PtrFromString(candidate)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return fmt.Errorf("path component is not a directory")
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("path traverses a reparse point")
		}
		return nil
	}
	if err := check(current); err != nil {
		return err
	}
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		if err := check(current); err != nil {
			return err
		}
	}
	return nil
}
