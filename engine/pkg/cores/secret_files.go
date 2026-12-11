package cores

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func createProtectedSecretFile(baseDir, prefix string, data []byte) (string, func() error, error) {
	if baseDir == "" { return "", nil, fmt.Errorf("secure sidecar config requires an application cache directory") }
	dir := filepath.Join(baseDir, "sidecar-secrets")
	if err := os.MkdirAll(dir, 0o700); err != nil { return "", nil, err }
	if err := protectSecretPath(dir, true); err != nil { return "", nil, err }
	f, err := os.CreateTemp(dir, prefix+"-*.json")
	if err != nil { return "", nil, err }
	path := f.Name()
	cleanup := func() error {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) { return nil }
		return err
	}
	if err := f.Chmod(0o600); err != nil { _ = f.Close(); _ = cleanup(); return "", nil, err }
	if err := protectSecretPath(path, false); err != nil { _ = f.Close(); cleanup(); return "", nil, err }
	if _, err := f.Write(data); err != nil { _ = f.Close(); _ = cleanup(); return "", nil, err }
	if err := f.Close(); err != nil { _ = cleanup(); return "", nil, err }
	return path, cleanup, nil
}
