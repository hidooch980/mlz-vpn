//go:build windows

package updater

import "golang.org/x/sys/windows"

// MoveFileEx without REPLACE_EXISTING atomically publishes a complete sibling
// directory and fails if the destination already exists.
func publishCoreDirectoryNoReplace(source,destination string) error {
	src,err:=windows.UTF16PtrFromString(source); if err!=nil{return err}
	dst,err:=windows.UTF16PtrFromString(destination); if err!=nil{return err}
	return windows.MoveFileEx(src,dst,windows.MOVEFILE_WRITE_THROUGH)
}
