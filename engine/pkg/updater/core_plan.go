package updater

import (
	"fmt"
	"sort"
	"strings"
)

// CoreUpdateCandidate is a verified-manifest entry that is strictly newer
// than the installed component. Planning never downloads, installs, or mutates.
type CoreUpdateCandidate struct {
	Component string   `json:"component"`
	Version   string   `json:"version"`
	Platform  string   `json:"platform"`
	Asset     CoreAsset `json:"asset"`
}

// PlanCoreUpdates returns only forward updates for a supported Windows platform.
// Call VerifyCoreManifest successfully before using this planner. Components
// without a known installed version are deliberately skipped (no blind bootstrap).
func PlanCoreUpdates(m *CoreManifest, platform string, installedVersions map[string]string) ([]CoreUpdateCandidate, error) {
	if m == nil || (m.Schema != CoreManifestSchema && m.Schema != CoreManifestSchemaV2) {
		return nil, fmt.Errorf("unsupported core update manifest")
	}
	switch platform {
	case "windows_amd64", "windows_arm64":
	default:
		return nil, fmt.Errorf("unsupported core update platform %q", platform)
	}
	if len(installedVersions) == 0 {
		return nil, nil
	}
	candidates := make([]CoreUpdateCandidate, 0, len(m.Components))
	for name, release := range m.Components {
		current, ok := installedVersions[name]
		if !ok || strings.TrimSpace(current) == "" {
			continue
		}
		remote := strings.TrimSpace(release.Version)
		if remote == "" || (!IsNewerVersion(remote, current)) {
			continue
		}
		asset, ok := release.Platforms[platform]
		if !ok {
			continue
		}
		if !AllowedDownloadURL(asset.URL) || !validSHA256Hex(asset.SHA256) ||
			asset.Size <= 0 || asset.Size > MaxCoreAssetBytes {
			return nil, fmt.Errorf("invalid update asset for %s/%s", name, platform)
		}
		candidates = append(candidates, CoreUpdateCandidate{
			Component: name, Version: remote, Platform: platform, Asset: asset,
		})
	}
	sort.Slice(candidates,func(i,j int)bool{return candidates[i].Component<candidates[j].Component})
	return candidates, nil
}
