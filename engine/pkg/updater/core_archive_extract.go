package updater

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractVerifiedCoreArchive extracts only the exact signed v2 inventory into
// a fresh staging directory. It never activates or executes extracted files.
// The destination parent must be private to the updater (not user-writable by
// untrusted principals); callers must choose a unique versioned destination.
func ExtractVerifiedCoreArchive(archivePath, destDir string, asset CoreAsset) error {
	if err := validateCoreArchiveInventory(asset); err != nil {
		return err
	}
	if strings.TrimSpace(archivePath) == "" || strings.TrimSpace(destDir) == "" {
		return fmt.Errorf("archive path and destination are required")
	}
	if err := verifyArchiveFile(archivePath, asset); err != nil { return err }
	if _, err := os.Lstat(destDir); err == nil {
		return fmt.Errorf("extraction destination already exists")
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(parent, ".mlz-extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open signed core zip: %w", err)
	}
	defer reader.Close()
	if len(reader.File) == 0 || len(reader.File) > MaxCoreArchiveFiles*2 {
		return fmt.Errorf("archive entry count exceeds limit")
	}
	expected := make(map[string]CoreArchiveFile, len(asset.Files))
	for _, item := range asset.Files {
		expected[item.Path] = item
	}
	seen := make(map[string]struct{}, len(expected))
	var expanded int64
	for _, entry := range reader.File {
		name := entry.Name
		if strings.HasSuffix(name, "/") {
			dirName := strings.TrimSuffix(name, "/")
			if !validArchiveMemberPath(dirName) || !archiveDirectoryExpected(dirName, expected) {
				return fmt.Errorf("unexpected archive directory %q", name)
			}
			if !entry.FileInfo().IsDir() || entry.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("unsafe archive directory %q", name)
			}
			continue
		}
		if !validArchiveMemberPath(name) {
			return fmt.Errorf("unsafe archive path %q", name)
		}
		item, ok := expected[name]
		if !ok {
			return fmt.Errorf("unexpected archive member %q", name)
		}
		folded := strings.ToLower(name)
		if _, ok := seen[folded]; ok {
			return fmt.Errorf("duplicate archive member %q", name)
		}
		seen[folded] = struct{}{}
		if !entry.Mode().IsRegular() || entry.Mode()&(os.ModeSymlink|os.ModeDevice|os.ModeNamedPipe|os.ModeSocket) != 0 {
			return fmt.Errorf("non-regular archive member %q", name)
		}
		if entry.UncompressedSize64 != uint64(item.Size) {
			return fmt.Errorf("declared expanded size mismatch for %q", name)
		}
		if expanded > MaxCoreExpandedBytes-item.Size {
			return fmt.Errorf("expanded archive size exceeds limit")
		}
		expanded += item.Size
		target := filepath.Join(tmpDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		in, err := entry.Open()
		if err != nil {
			out.Close()
			return err
		}
		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, item.Size+1))
		closeInErr := in.Close()
		syncErr := out.Sync()
		closeOutErr := out.Close()
		if copyErr != nil { return copyErr }
		if closeInErr != nil { return closeInErr }
		if syncErr != nil { return syncErr }
		if closeOutErr != nil { return closeOutErr }
		if written != item.Size {
			return fmt.Errorf("expanded size mismatch for %q", name)
		}
		if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, item.SHA256) {
			return fmt.Errorf("member SHA-256 mismatch for %q", name)
		}
		if name == asset.EntryPoint {
			if err := os.Chmod(target, 0o700); err != nil { return err }
		}
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("archive is missing signed inventory members")
	}
	// The parent must be private and the caller must use unique versioned paths.
	// Mkdir reserves the destination atomically without replacing an existing path;
	// files are moved into this inert staging directory only after full verification.
	if err := os.Mkdir(destDir,0o700); err != nil {
		return fmt.Errorf("reserve fresh extraction destination without replacement: %w",err)
	}
	published := false
	defer func(){ if !published { _ = os.RemoveAll(destDir) } }()
	for _, item := range asset.Files {
		source := filepath.Join(tmpDir,filepath.FromSlash(item.Path))
		target := filepath.Join(destDir,filepath.FromSlash(item.Path))
		if err := os.MkdirAll(filepath.Dir(target),0o700); err != nil { return err }
		if err := os.Rename(source,target); err != nil { return fmt.Errorf("publish staged member %q: %w",item.Path,err) }
	}
	published = true
	return nil
}

func archiveDirectoryExpected(dir string, expected map[string]CoreArchiveFile) bool {
	prefix := dir + "/"
	for name := range expected {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func verifyArchiveFile(archivePath string, asset CoreAsset) error {
	info, err := os.Lstat(archivePath)
	if err != nil { return err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != asset.Size {
		return fmt.Errorf("archive file type or size does not match signed metadata")
	}
	f, err := os.Open(archivePath)
	if err != nil { return err }
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, asset.Size+1))
	if err != nil { return err }
	if n != asset.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), asset.SHA256) {
		return fmt.Errorf("archive SHA-256 or size verification failed")
	}
	return nil
}
