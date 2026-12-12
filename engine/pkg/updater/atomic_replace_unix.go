//go:build !windows

package updater

import "os"

func atomicReplaceFile(source,destination string) error {
	return os.Rename(source,destination)
}
