package cores

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Locking test for the smart core-update wave: every core is bundled in
// the app (no separate phone install), the manifest matches the pins the
// release workflow actually ships, and the auto-update policy stays
// stable-only with major bumps held for review.
func TestCoreManifestBundledAndInSync(t *testing.T) {
	m, err := loadCoreManifest()
	if err != nil {
		t.Fatalf("manifest parse: %v", err)
	}
	if !m.Policy.StableOnly || !m.Policy.AutoMergePatchAndMinor ||
		!m.Policy.HoldMajorForReview || !m.Policy.RequireOfficialSource ||
		!m.Policy.RequireSHA256Pin || !m.Policy.RequireConfigTests ||
		!m.Policy.BundledInApp || m.Policy.SeparatePhoneInstall {
		t.Fatalf("unsafe core-update policy: %+v", m.Policy)
	}
	want := map[string]bool{
		"sing-box": false, "xray": false, "psiphon": false, "tor": false,
		"usque": false, "byedpi": false, "dnstt": false,
	}
	versions := map[string]string{}
	for _, c := range m.Cores {
		if _, ok := want[c.ID]; !ok {
			t.Fatalf("unexpected core %q", c.ID)
		}
		want[c.ID] = true
		if !c.Bundled {
			t.Fatalf("core %s is not bundled in the app", c.ID)
		}
		if c.Version == "" || c.Repo == "" || c.Source == "" {
			t.Fatalf("core %s missing version/source: %+v", c.ID, c)
		}
		if !c.AutoUpdate && c.HoldFA == "" {
			t.Fatalf("core %s held without a Persian reason", c.ID)
		}
		versions[c.ID] = c.Version
	}
	for id, seen := range want {
		if !seen {
			t.Fatalf("core %s missing from manifest", id)
		}
	}

	root := filepath.Join("..", "..", "..")
	release, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{
		"SING_BOX_VERSION":          versions["sing-box"],
		"XRAY_VERSION":              versions["xray"],
		"PSIPHON_SOURCE_COMMIT":     versions["psiphon"],
		"TOR_EXPERT_BUNDLE_VERSION": versions["tor"],
		"USQUE_VERSION":             versions["usque"],
		"BYEDPI_VERSION":            versions["byedpi"],
		"DNSTT_VERSION":             versions["dnstt"],
	}
	for env, version := range pins {
		if !strings.Contains(string(release), env+": '"+version+"'") {
			t.Fatalf("release.yml pin %s does not match manifest version %s", env, version)
		}
	}
	gomod, err := os.ReadFile(filepath.Join(root, "engine", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gomod), "github.com/sagernet/sing-box v"+versions["sing-box"]) {
		t.Fatalf("engine/go.mod sing-box does not match manifest %s", versions["sing-box"])
	}
	if got := CoreVersions(); len(got) != len(want) {
		t.Fatalf("CoreVersions() = %d cores, want %d", len(got), len(want))
	}
}
