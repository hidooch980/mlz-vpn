package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// downloadCoreAssetFromManifest stages one Windows archive after a service-bound
// accepted check has verified the signed catalog, version, sequence and platform.
func downloadCoreAssetFromManifest(ctx context.Context,manifest *CoreManifest,publicKey string,now time.Time,lastSequence int64,component,version,platform,destPath string,localProxyPort int) error {
	expectedPlatform,platformErr:=currentWindowsCorePlatform()
	if platformErr!=nil{return platformErr}
	if platform!=expectedPlatform{return fmt.Errorf("core asset platform %q does not match this device %q",platform,expectedPlatform)}
	asset,err:=verifiedCoreAssetFromManifest(manifest,publicKey,now,lastSequence,component,version,platform)
	if err!=nil{return err}
	return downloadCoreAsset(ctx,asset,destPath,localProxyPort)
}

func downloadCoreAsset(ctx context.Context, asset CoreAsset, destPath string, localProxyPort int) error {
	if ctx==nil{return fmt.Errorf("core download context is nil")}
	if !AllowedDownloadURL(asset.URL) {
		return fmt.Errorf("core update URL host is not allowlisted")
	}
	if !validSHA256Hex(asset.SHA256) || asset.Size <= 0 || asset.Size > MaxCoreAssetBytes {
		return fmt.Errorf("invalid signed core asset metadata")
	}
	if strings.TrimSpace(destPath) == "" {
		return fmt.Errorf("core update destination is empty")
	}
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil { return err }
	if err:=verifyRealDirectoryPath(dir);err!=nil{return fmt.Errorf("core staging directory is not a real protected directory: %w",err)}
	client := &http.Client{
		Timeout: 3 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxDownloadRedirects || !AllowedDownloadURL(req.URL.String()) {
				return fmt.Errorf("core update redirect rejected")
			}
			return nil
		},
	}
	if localProxyPort > 0 {
		u, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", localProxyPort))
		if err != nil { return err }
		client.Transport = &http.Transport{Proxy: http.ProxyURL(u)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil { return err }
	resp, err := client.Do(req)
	if err != nil { return err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { return fmt.Errorf("core download failed: HTTP %d", resp.StatusCode) }
	if resp.ContentLength >= 0 && resp.ContentLength != asset.Size {
		return fmt.Errorf("core asset length mismatch: got %d expected %d", resp.ContentLength, asset.Size)
	}

	tmp, err := os.CreateTemp(dir, ".mlz-core-*.part")
	if err != nil { return err }
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil { tmp.Close(); return err }
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, asset.Size+1))
	if copyErr != nil { tmp.Close(); return copyErr }
	if n != asset.Size { tmp.Close(); return fmt.Errorf("core asset length mismatch: got %d expected %d", n, asset.Size) }
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, strings.TrimSpace(asset.SHA256)) {
		tmp.Close()
		return fmt.Errorf("core asset SHA-256 mismatch")
	}
	if err := tmp.Sync(); err != nil { tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	// Publish without replacing an existing versioned staging artifact.
	// The temporary file is created in the destination directory, so the hard
	// link is same-volume and atomic. If the filesystem cannot provide this
	// no-replace operation, fail closed rather than overwrite an artifact.
	if err := os.Link(tmpPath, destPath); err != nil {
		return fmt.Errorf("publish staged core without replacement: %w", err)
	}
	return nil
}
