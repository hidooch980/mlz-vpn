package updater

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"testing"
	"time"
)

func signedCoreManifest(t *testing.T, now time.Time) (string, ed25519.PrivateKey, *CoreManifest) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	m := &CoreManifest{
		Schema: CoreManifestSchema, Sequence: 2,
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
		Components: map[string]CoreRelease{
			"sing-box": {Version: "1.14.4", Platforms: map[string]CoreAsset{
				"windows_amd64": {URL:"https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip", SHA256:hex.EncodeToString(make([]byte,32)), Size:1024},
			}},
		},
	}
	raw, err := CanonicalCoreManifestBytes(m)
	if err != nil { t.Fatal(err) }
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	return base64.StdEncoding.EncodeToString(pub), priv, m
}

func TestVerifyCoreManifest(t *testing.T) {
	now := time.Now().UTC()
	pub, _, m := signedCoreManifest(t, now)
	if err := VerifyCoreManifest(pub, m, now, 1); err != nil { t.Fatalf("valid manifest rejected: %v", err) }
	if err := VerifyCoreManifest(pub, m, now, 2); err == nil { t.Fatal("manifest rollback accepted") }
	tampered := *m
	tampered.Sequence++
	if err := VerifyCoreManifest(pub, &tampered, now, 1); err == nil { t.Fatal("tampered manifest accepted") }
}

func TestVerifyCoreManifestRejectsUntrustedAssetAndExpiredManifest(t *testing.T) {
	now := time.Now().UTC()
	pub, priv, m := signedCoreManifest(t, now)
	m.Components["sing-box"].Platforms["windows_amd64"] = CoreAsset{
		URL:"https://evil.example/evil.zip", SHA256:m.Components["sing-box"].Platforms["windows_amd64"].SHA256, Size:1024,
	}
	raw, err := CanonicalCoreManifestBytes(m)
	if err != nil { t.Fatal(err) }
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	if err := VerifyCoreManifest(pub, m, now, 1); err == nil { t.Fatal("untrusted asset URL accepted") }

	_, _, expired := signedCoreManifest(t, now.Add(-10*24*time.Hour))
	if err := VerifyCoreManifest(pub, expired, now, 1); err == nil { t.Fatal("expired manifest accepted") }
}

func TestVerifyCoreManifestRejectsAndroidStandaloneCore(t *testing.T) {
	now := time.Now().UTC()
	pub, priv, m := signedCoreManifest(t, now)
	release := m.Components["sing-box"]
	release.Platforms["android_arm64"] = CoreAsset{
		URL:"https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box-android.zip",
		SHA256:hex.EncodeToString(make([]byte,32)), Size:1024,
	}
	m.Components["sing-box"] = release
	raw, err := CanonicalCoreManifestBytes(m)
	if err != nil { t.Fatal(err) }
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	if err := VerifyCoreManifest(pub, m, now, 1); err == nil {
		t.Fatal("Android standalone core update must be rejected; Android core ships with the app/AAR")
	}
}

func TestDecodeCoreManifestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	now := time.Now().UTC()
	_, _, manifest := signedCoreManifest(t, now)
	raw, err := CanonicalCoreManifestBytes(manifest)
	if err != nil { t.Fatal(err) }
	if _, err := DecodeCoreManifest(raw); err != nil {
		t.Fatalf("valid strict manifest rejected: %v", err)
	}
	unknown := append([]byte(nil), raw...)
	unknown = append(unknown[:len(unknown)-1], []byte(`,"unexpected_policy":{"execute":true}}`)...)
	if _, err := DecodeCoreManifest(unknown); err == nil {
		t.Fatal("unknown manifest field accepted")
	}
	trailing := append(append([]byte(nil), raw...), []byte(` {}`)...)
	if _, err := DecodeCoreManifest(trailing); err == nil {
		t.Fatal("trailing JSON value accepted")
	}
}

func TestDecodeCoreManifestRejectsDuplicateJSONKeys(t *testing.T) {
	duplicate := []byte(`{"schema":"mlz.core-updates.v1","schema":"mlz.core-updates.v1"}`)
	if _, err := DecodeCoreManifest(duplicate); err == nil {
		t.Fatal("duplicate JSON object key accepted")
	}
}

func TestDecodeCoreManifestRejectsCaseFoldedKeys(t *testing.T) {
	raw := []byte(`{"schema":"mlz.core-updates.v1","Schema":"mlz.core-updates.v1"}`)
	if _, err := DecodeCoreManifest(raw); err == nil {
		t.Fatal("case-folded duplicate JSON keys accepted")
	}
}

func TestVerifyCoreManifestRejectsUnsafeVersionTokens(t *testing.T) {
	now:=time.Now().UTC()
	pub,priv,m:=signedCoreManifest(t,now)
	release:=m.Components["sing-box"]
	release.Version="../escape"
	m.Components["sing-box"]=release
	raw,err:=CanonicalCoreManifestBytes(m);if err!=nil{t.Fatal(err)}
	m.Signature=base64.StdEncoding.EncodeToString(ed25519.Sign(priv,raw))
	if err:=VerifyCoreManifest(pub,m,now,1);err==nil{t.Fatal("unsafe version token accepted")}
}
