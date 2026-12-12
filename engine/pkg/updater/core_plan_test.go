package updater

import (
	"encoding/hex"
	"testing"
)

func TestPlanCoreUpdatesOnlyPlansStrictForwardWindowsUpdates(t *testing.T) {
	m := &CoreManifest{
		Schema: CoreManifestSchema,
		Components: map[string]CoreRelease{
			"sing-box": {Version: "1.14.5", Platforms: map[string]CoreAsset{
				"windows_amd64": {URL: "https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip", SHA256: hex.EncodeToString(make([]byte, 32)), Size: 1024},
			}},
			"xray": {Version: "1.8.24", Platforms: map[string]CoreAsset{
				"windows_amd64": {URL: "https://github.com/hidooch980/mlz-vpn/releases/download/cores/xray.zip", SHA256: hex.EncodeToString(make([]byte, 32)), Size: 2048},
			}},
		},
	}
	got, err := PlanCoreUpdates(m, "windows_amd64", map[string]string{
		"sing-box": "1.14.4",
		"xray": "1.8.24",
		"tor": "0.4.8",
	})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Component != "sing-box" || got[0].Version != "1.14.5" {
		t.Fatalf("unexpected candidates: %#v", got)
	}
}

func TestPlanCoreUpdatesSkipsUnknownBaselineAndUnsupportedPlatforms(t *testing.T) {
	m := &CoreManifest{Schema: CoreManifestSchema, Components: map[string]CoreRelease{
		"sing-box": {Version: "1.14.5", Platforms: map[string]CoreAsset{
			"windows_amd64": {URL: "https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip", SHA256: hex.EncodeToString(make([]byte, 32)), Size: 1024},
		}},
	}}
	got, err := PlanCoreUpdates(m, "windows_amd64", map[string]string{})
	if err != nil || len(got) != 0 { t.Fatalf("unknown baseline should be skipped: %#v, %v", got, err) }
	if _, err := PlanCoreUpdates(m, "android_arm64", map[string]string{"sing-box":"1.14.4"}); err == nil {
		t.Fatal("Android standalone core planning must be rejected")
	}
}

func TestPlanCoreUpdatesRejectsInvalidCandidateAsset(t *testing.T) {
	m := &CoreManifest{Schema: CoreManifestSchema, Components: map[string]CoreRelease{
		"sing-box": {Version: "1.14.5", Platforms: map[string]CoreAsset{
			"windows_amd64": {URL: "https://evil.example/core.zip", SHA256: hex.EncodeToString(make([]byte, 32)), Size: 1024},
		}},
	}}
	if _, err := PlanCoreUpdates(m, "windows_amd64", map[string]string{"sing-box":"1.14.4"}); err == nil {
		t.Fatal("untrusted candidate asset accepted")
	}
}
