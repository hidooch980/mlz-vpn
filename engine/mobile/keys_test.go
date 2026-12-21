package mobile

import (
	"crypto/ed25519"
	"encoding/base64"
	"regexp"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

// The feed keeps its own Ed25519 identity. Update manifests are signed
// keylessly by the release workflow, so there is no release public key in
// this binary to keep separate; instead the pinned Sigstore identity policy
// must stay exact.
func TestFeedKeyValidAndReleaseIdentityPinned(t *testing.T) {
	feed, err := base64.StdEncoding.DecodeString(feedPublicKey)
	if err != nil || len(feed) != ed25519.PublicKeySize {
		t.Fatal("feed public key must be a valid Ed25519 public key")
	}
	if updater.ReleaseOIDCIssuer != "https://token.actions.githubusercontent.com" {
		t.Fatalf("unexpected release OIDC issuer %q", updater.ReleaseOIDCIssuer)
	}
	re := regexp.MustCompile(updater.ReleaseWorkflowIdentityRegexp)
	good := "https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/tags/v1.2.0"
	if !re.MatchString(good) {
		t.Fatalf("release identity regexp must accept %q", good)
	}
	for _, bad := range []string{
		"https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/heads/main",
		"https://github.com/hidooch980/mlz-vpn/.github/workflows/ci-engine.yml@refs/tags/v1.2.0",
		"https://github.com/attacker/mlz-vpn/.github/workflows/release.yml@refs/tags/v1.2.0",
		"https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/tags/v1.2",
	} {
		if re.MatchString(bad) {
			t.Fatalf("release identity regexp must reject %q", bad)
		}
	}
}

// Wave 1.1.0 rotation slot: shipped empty; once the owner fills it, it must
// be a valid Ed25519 public key distinct from the current feed key.
func TestFeedNextKeySlotIsEmptyOrValidAndDistinct(t *testing.T) {
	if feedPublicKeyNext == "" {
		return // rotation not started yet
	}
	next, err := base64.StdEncoding.DecodeString(feedPublicKeyNext)
	if err != nil || len(next) != ed25519.PublicKeySize {
		t.Fatal("next feed public key must be a valid Ed25519 public key")
	}
	if feedPublicKeyNext == feedPublicKey {
		t.Fatal("next feed key must differ from the current feed key")
	}
}
