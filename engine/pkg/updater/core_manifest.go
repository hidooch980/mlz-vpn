package updater

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	CoreManifestSchema = "mlz.core-updates.v1"
	CoreManifestSchemaV2 = "mlz.core-updates.v2"
	MaxCoreArchiveFiles = 128
	MaxCoreExpandedBytes = int64(512 << 20)
	MaxCoreManifestAge = 7 * 24 * time.Hour
	MaxCoreAssetBytes  = int64(256 << 20)
)

// CoreManifest is a separately signed catalog for independently packaged
// desktop sidecar cores. Android's statically linked sing-box is not eligible.
type CoreManifest struct {
	Schema     string                 `json:"schema"`
	Sequence   int64                  `json:"sequence"`
	IssuedAt   time.Time              `json:"issued_at"`
	ExpiresAt  time.Time              `json:"expires_at"`
	Components map[string]CoreRelease `json:"components"`
	Signature  string                 `json:"signature,omitempty"`
}

type CoreRelease struct {
	Version   string                `json:"version"`
	Platforms map[string]CoreAsset  `json:"platforms"`
}

type CoreAsset struct {
	URL string `json:"url"`
	SHA256 string `json:"sha256"`
	Size int64 `json:"size"`
	ArchiveFormat string `json:"archive_format,omitempty"`
	EntryPoint string `json:"entry_point,omitempty"`
	Files []CoreArchiveFile `json:"files,omitempty"`
}

type CoreArchiveFile struct {
	Path string `json:"path"`
	Size int64 `json:"size"`
	SHA256 string `json:"sha256"`
}

// DecodeCoreManifest rejects unknown fields and trailing JSON values. This
// prevents an older client from silently accepting fields that a newer schema
// may assign security-sensitive meaning to.
func DecodeCoreManifest(raw []byte) (*CoreManifest, error) {
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var manifest CoreManifest
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode core update manifest: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("core update manifest contains trailing JSON")
		}
		return nil, fmt.Errorf("invalid trailing core manifest data: %w", err)
	}
	return &manifest, nil
}


func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := scanUniqueJSONValue(decoder, 0); err != nil {
		return fmt.Errorf("invalid core manifest JSON: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil { return fmt.Errorf("core manifest contains trailing JSON") }
		return fmt.Errorf("invalid trailing core manifest data: %w", err)
	}
	return nil
}

func scanUniqueJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 64 { return fmt.Errorf("JSON nesting limit exceeded") }
	token, err := decoder.Token()
	if err != nil { return err }
	delim, ok := token.(json.Delim)
	if !ok { return nil }
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil { return err }
			key, ok := keyToken.(string)
			if !ok { return fmt.Errorf("object key is not a string") }
			foldedKey := strings.ToLower(key)
			if _, exists := seen[foldedKey]; exists { return fmt.Errorf("duplicate or case-colliding JSON key %q", key) }
			seen[foldedKey] = struct{}{}
			if err := scanUniqueJSONValue(decoder, depth+1); err != nil { return err }
		}
		end, err := decoder.Token()
		if err != nil { return err }
		if end != json.Delim('}') { return fmt.Errorf("unterminated JSON object") }
	case '[':
		for decoder.More() {
			if err := scanUniqueJSONValue(decoder, depth+1); err != nil { return err }
		}
		end, err := decoder.Token()
		if err != nil { return err }
		if end != json.Delim(']') { return fmt.Errorf("unterminated JSON array") }
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}

func CanonicalCoreManifestBytes(m *CoreManifest) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("core update manifest is missing")
	}
	copy := *m
	copy.Signature = ""
	return json.Marshal(copy)
}

// VerifyCoreManifest authenticates the catalog and rejects stale, future,
// rolled-back, oversized, or untrusted download entries. It never installs.
// Only Windows sidecars are eligible: Android cores are bundled into the signed app/AAR.
func VerifyCoreManifest(publicKeyBase64 string, m *CoreManifest, now time.Time, lastSequence int64) error {
	if m == nil || (m.Schema != CoreManifestSchema && m.Schema != CoreManifestSchemaV2) {
		return fmt.Errorf("unsupported core update manifest schema")
	}
	if m.Sequence <= 0 || m.Sequence <= lastSequence {
		return fmt.Errorf("core update manifest sequence rollback")
	}
	if m.IssuedAt.IsZero() || m.ExpiresAt.IsZero() ||
		m.IssuedAt.After(now.Add(10*time.Minute)) ||
		!m.ExpiresAt.After(now) ||
		m.ExpiresAt.Sub(m.IssuedAt) > MaxCoreManifestAge ||
		m.ExpiresAt.Before(m.IssuedAt) {
		return fmt.Errorf("core update manifest is outside its validity window")
	}
	if len(m.Components) == 0 || len(m.Components) > 16 {
		return fmt.Errorf("invalid core component count")
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKeyBase64))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid core update public key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("invalid core update signature encoding")
	}
	raw, err := CanonicalCoreManifestBytes(m)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), raw, sig) {
		return fmt.Errorf("core update manifest signature mismatch")
	}

	for name, release := range m.Components {
		switch name {
		case "sing-box", "xray", "dnstt-client", "tor", "lyrebird", "psiphon":
		default:
			return fmt.Errorf("unrecognized core component %q", name)
		}
		if strings.TrimSpace(release.Version) == "" || len(release.Platforms) == 0 {
			return fmt.Errorf("incomplete release metadata for %q", name)
		}
		for platform, asset := range release.Platforms {
			switch platform {
			case "windows_amd64", "windows_arm64":
			default:
				return fmt.Errorf("unsupported core platform %q", platform)
			}
			if !AllowedDownloadURL(asset.URL) || !validSHA256Hex(asset.SHA256) || asset.Size <= 0 || asset.Size > MaxCoreAssetBytes {
				return fmt.Errorf("invalid or untrusted asset for %s/%s", name, platform)
			}
			if m.Schema == CoreManifestSchemaV2 {
				if err := validateCoreArchiveInventory(asset); err != nil {
					return fmt.Errorf("invalid archive inventory for %s/%s: %w", name, platform, err)
				}
			} else if asset.ArchiveFormat != "" || asset.EntryPoint != "" || len(asset.Files) != 0 {
				return fmt.Errorf("v1 core manifest cannot declare archive inventory")
			}
		}
	}
	return nil
}
