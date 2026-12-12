//go:build !windows

package updater

import (
	"fmt"
	"os"
)

// Unix fallback is used by cross-platform unit tests. Production standalone
// core updates are Windows-only. Rename is same-filesystem and publishes the
// complete directory in one operation; an existing destination is rejected.
func publishCoreDirectoryNoReplace(source,destination string) error {
	if _,err:=os.Lstat(destination); err==nil {
		return fmt.Errorf("destination already exists")
	} else if !os.IsNotExist(err) { return err }
	return os.Rename(source,destination)
}
