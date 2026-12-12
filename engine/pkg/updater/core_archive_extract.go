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
	"time"
)

// extractCoreArchiveFromManifest extracts only the exact signed v2 inventory
// after the service has revalidated the accepted catalog. It never executes files.
// The destination parent must be private to the updater (not user-writable by
// untrusted principals); callers must choose a unique versioned destination.
func extractCoreArchiveFromManifest(archivePath,destDir string,manifest *CoreManifest,publicKey string,now time.Time,lastSequence int64,component,version,platform string) error {
	expectedPlatform,err:=currentWindowsCorePlatform()
	if err!=nil{return err}
	if platform!=expectedPlatform{return fmt.Errorf("archive platform %q does not match this device %q",platform,expectedPlatform)}
	asset,err:=verifiedCoreAssetFromManifest(manifest,publicKey,now,lastSequence,component,version,platform)
	if err!=nil{return err}
	return extractCoreArchive(archivePath,destDir,asset)
}

func extractCoreArchive(archivePath, destDir string, asset CoreAsset) error {
	if err := validateCoreArchiveInventory(asset); err != nil {
		return err
	}
	if strings.TrimSpace(archivePath) == "" || strings.TrimSpace(destDir) == "" {
		return fmt.Errorf("archive path and destination are required")
	}
	archiveFile, reader, err := openVerifiedArchive(archivePath,asset)
	if err != nil { return err }
	defer archiveFile.Close()
	if _, err := os.Lstat(destDir); err == nil {
		return fmt.Errorf("extraction destination already exists")
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(destDir)
	absParent, err := filepath.Abs(parent)
	if err != nil { return err }
	if err := verifyRealDirectoryPath(absParent); err != nil {
		return fmt.Errorf("extraction parent must be an existing real protected directory: %w",err)
	}
	tmpDir, err := os.MkdirTemp(parent, ".mlz-extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	if len(reader.File) == 0 || len(reader.File) > MaxCoreArchiveFiles*2 {
		return fmt.Errorf("archive entry count exceeds limit")
	}
	expected := make(map[string]CoreArchiveFile, len(asset.Files))
	for _, item := range asset.Files {
		expected[item.Path] = item
	}
	seen := make(map[string]struct{}, len(expected))
	seenDirs:=make(map[string]struct{})
	var expanded int64
	for _, entry := range reader.File {
		name := entry.Name
		if strings.HasSuffix(name, "/") {
			dirName := strings.TrimSuffix(name, "/")
			foldedDir:=strings.ToLower(dirName)
			if _,exists:=seenDirs[foldedDir];exists{return fmt.Errorf("duplicate archive directory %q",dirName)}
			seenDirs[foldedDir]=struct{}{}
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
	// The complete verified tree is still private under tmpDir. Publish the
	// directory with one same-volume rename; never expose a partially populated
	// destination and never replace an existing version directory.
	if err := publishCoreDirectoryNoReplace(tmpDir, destDir); err != nil {
		return fmt.Errorf("publish verified core directory: %w", err)
	}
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

func openVerifiedArchive(archivePath string,asset CoreAsset)(*os.File,*zip.Reader,error) {
	if !validSHA256Hex(asset.SHA256)||asset.Size<=0||asset.Size>MaxCoreAssetBytes {
		return nil,nil,fmt.Errorf("signed archive size or digest is invalid")
	}
	linkInfo,err:=os.Lstat(archivePath)
	if err!=nil{return nil,nil,err}
	if !linkInfo.Mode().IsRegular()||linkInfo.Mode()&os.ModeSymlink!=0||linkInfo.Size()!=asset.Size {
		return nil,nil,fmt.Errorf("archive file type or size does not match signed metadata")
	}
	f,err:=os.Open(archivePath)
	if err!=nil{return nil,nil,err}
	fail:=func(err error)(*os.File,*zip.Reader,error){_ = f.Close();return nil,nil,err}
	fileInfo,err:=f.Stat()
	if err!=nil{return fail(err)}
	if !fileInfo.Mode().IsRegular()||!os.SameFile(linkInfo,fileInfo)||fileInfo.Size()!=asset.Size {
		return fail(fmt.Errorf("archive changed while opening"))
	}
	h:=sha256.New()
	n,err:=io.Copy(h,io.LimitReader(f,asset.Size+1))
	if err!=nil{return fail(err)}
	if n!=asset.Size||!strings.EqualFold(hex.EncodeToString(h.Sum(nil)),asset.SHA256) {
		return fail(fmt.Errorf("archive SHA-256 or size verification failed"))
	}
	if _,err:=f.Seek(0,io.SeekStart);err!=nil{return fail(err)}
	reader,err:=zip.NewReader(f,fileInfo.Size())
	if err!=nil{return fail(fmt.Errorf("open signed core zip: %w",err))}
	return f,reader,nil
}
