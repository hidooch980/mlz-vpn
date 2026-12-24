package cores

import (
	_ "embed"
	"encoding/json"
	"sync"
)

// CoreVersionInfo is one bundled core as shipped inside the app. The
// manifest is the single source the smart core-update pipeline patches;
// the app never downloads or installs a core separately on the phone —
// a newer core only arrives with a newer, signed app release.
//
//go:embed core-versions.json
var coreVersionsJSON []byte

type CoreVersionInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Source     string `json:"source"`
	Repo       string `json:"repo"`
	Bundled    bool   `json:"bundled"`
	AutoUpdate bool   `json:"auto_update"`
	HoldFA     string `json:"hold_reason_fa,omitempty"`
}

type coreManifest struct {
	Policy struct {
		StableOnly             bool `json:"stable_only"`
		AutoMergePatchAndMinor bool `json:"auto_merge_patch_and_minor"`
		HoldMajorForReview     bool `json:"hold_major_for_review"`
		RequireOfficialSource  bool `json:"require_official_source"`
		RequireSHA256Pin       bool `json:"require_sha256_pin"`
		RequireConfigTests     bool `json:"require_config_tests"`
		BundledInApp           bool `json:"bundled_in_app"`
		SeparatePhoneInstall   bool `json:"separate_phone_install"`
	} `json:"policy"`
	Cores []CoreVersionInfo `json:"cores"`
}

var (
	manifestOnce sync.Once
	manifest     coreManifest
	manifestErr  error
)

func loadCoreManifest() (coreManifest, error) {
	manifestOnce.Do(func() {
		manifestErr = json.Unmarshal(coreVersionsJSON, &manifest)
	})
	return manifest, manifestErr
}

// CoreVersions returns the bundled core versions for the UI snapshot.
func CoreVersions() []CoreVersionInfo {
	m, err := loadCoreManifest()
	if err != nil {
		return nil
	}
	out := make([]CoreVersionInfo, len(m.Cores))
	copy(out, m.Cores)
	return out
}
