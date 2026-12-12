package updater

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCoreUpdateLockSerializesProcessesAndHonorsCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(),"state","update.lock")
	first, err := AcquireCoreUpdateLock(context.Background(),path)
	if err != nil { t.Fatal(err) }
	defer first.Close()

	ctx,cancel := context.WithTimeout(context.Background(),150*time.Millisecond)
	defer cancel()
	started := time.Now()
	if second, err := AcquireCoreUpdateLock(ctx,path); err == nil {
		second.Close()
		t.Fatal("second updater acquired an exclusive lock")
	}
	if time.Since(started) < 100*time.Millisecond {
		t.Fatal("lock acquisition did not wait for the held lock")
	}
	if err := first.Close(); err != nil { t.Fatal(err) }
	third, err := AcquireCoreUpdateLock(context.Background(),path)
	if err != nil { t.Fatalf("lock not released: %v",err) }
	third.Close()
}
