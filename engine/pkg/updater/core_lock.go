package updater

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CoreUpdateLock is an OS-backed inter-process exclusive lock.
type CoreUpdateLock struct {
	file *os.File
}

// AcquireCoreUpdateLock serializes updater processes sharing a protected lock path.
// The containing directory must be ACL-restricted to the application user/admin.
func AcquireCoreUpdateLock(ctx context.Context, lockPath string) (*CoreUpdateLock, error) {
	if ctx == nil { return nil, fmt.Errorf("core update lock context is nil") }
	if lockPath == "" { return nil, fmt.Errorf("core update lock path is empty") }
	if err := ctx.Err(); err != nil { return nil, err }
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil { return nil, err }
	if err:=verifyRealDirectoryPath(filepath.Dir(lockPath));err!=nil{return nil,fmt.Errorf("core update lock directory is not protected: %w",err)}
	if info,err:=os.Lstat(lockPath); err==nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0 { return nil,fmt.Errorf("core update lock path is not a regular file") }
	} else if !os.IsNotExist(err) { return nil,err }
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return nil, err }
	openedInfo,statErr:=f.Stat()
	pathInfo,pathErr:=os.Lstat(lockPath)
	if statErr!=nil||pathErr!=nil||!openedInfo.Mode().IsRegular()||!os.SameFile(openedInfo,pathInfo) {
		_ = f.Close()
		if statErr!=nil{return nil,statErr};if pathErr!=nil{return nil,pathErr}
		return nil,fmt.Errorf("core update lock file changed while opening")
	}
	for {
		locked, lockErr := tryCoreFileLock(f)
		if lockErr != nil { f.Close(); return nil, lockErr }
		if locked { return &CoreUpdateLock{file:f}, nil }
		timer := time.NewTimer(50*time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = f.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// Close releases the OS lock and closes its handle.
func (l *CoreUpdateLock) Close() error {
	if l == nil || l.file == nil { return nil }
	file := l.file
	l.file = nil
	unlockErr := unlockCoreFile(file)
	closeErr := file.Close()
	if unlockErr != nil { return unlockErr }
	return closeErr
}
