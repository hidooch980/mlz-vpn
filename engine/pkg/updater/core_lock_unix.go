//go:build !windows

package updater

import (
	"os"
	"syscall"
)

func tryCoreFileLock(f *os.File) (bool,error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil { return true,nil }
	if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN { return false,nil }
	return false,err
}
func unlockCoreFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
