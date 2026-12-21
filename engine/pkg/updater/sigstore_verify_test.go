package updater

import (
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/testing/ca"
)

const (
	testReleaseIdentity = "https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/tags/v1.2.0"
	testManifest        = `{"version":"1.2.0","build_number":200,"assets":{}}`
)

// Positive and negative keyless verification against a virtual Sigstore:
// the fixture mints a real Fulcio-style leaf certificate, Rekor entry, and
// RFC 3161 timestamp, so verifySignedEntity runs the same certificate,
// transparency-log, observer-timestamp, identity, and artifact checks as
// production. Only the trusted material differs (virtual instead of the
// embedded public-good root).
func TestVerifySignedEntityKeylessPolicy(t *testing.T) {
	virtual, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(testManifest)

	entity, err := virtual.Sign(testReleaseIdentity, ReleaseOIDCIssuer, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySignedEntity(virtual, entity, manifest); err != nil {
		t.Fatalf("valid keyless signature rejected: %v", err)
	}

	// Tampered manifest bytes: the bundle no longer covers the artifact.
	tampered := []byte(strings.Replace(testManifest, "1.2.0", "9.9.9", 1))
	if err := verifySignedEntity(virtual, entity, tampered); err == nil {
		t.Fatal("tampered manifest accepted")
	}

	// Wrong workflow identity (branch ref instead of a version tag).
	branch, err := virtual.Sign(
		"https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/heads/main",
		ReleaseOIDCIssuer, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySignedEntity(virtual, branch, manifest); err == nil {
		t.Fatal("branch-ref identity accepted")
	}

	// Wrong repository.
	otherRepo, err := virtual.Sign(
		"https://github.com/attacker/mlz-vpn/.github/workflows/release.yml@refs/tags/v1.2.0",
		ReleaseOIDCIssuer, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySignedEntity(virtual, otherRepo, manifest); err == nil {
		t.Fatal("foreign repository identity accepted")
	}

	// Wrong OIDC issuer.
	otherIssuer, err := virtual.Sign(testReleaseIdentity, "https://accounts.google.com", manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySignedEntity(virtual, otherIssuer, manifest); err == nil {
		t.Fatal("foreign issuer accepted")
	}
}

// The production entry point must fail closed on anything that is not a real
// Sigstore bundle for the pinned identity, including a bundle minted by an
// untrusted (virtual) Sigstore.
func TestVerifyManifestBundleFailsClosed(t *testing.T) {
	manifest := []byte(testManifest)
	cases := map[string][]byte{
		"missing bundle":  nil,
		"empty bundle":    {},
		"garbage bundle":  []byte("not json"),
		"wrong shape":     []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`),
		"legacy sigfield": []byte(`{"signature":"AAAA"}`),
	}
	for name, bundleBytes := range cases {
		if err := VerifyManifestBundle(manifest, bundleBytes); err == nil {
			t.Errorf("%s: expected verification to fail", name)
		}
	}
	if err := VerifyManifestBundle(nil, []byte("{}")); err == nil {
		t.Error("empty manifest: expected verification to fail")
	}
}

// The embedded trusted-root snapshot must parse and carry the public-good
// material the policy needs (Fulcio CA, Rekor, CT log, TSA).
func TestEmbeddedTrustedRootParses(t *testing.T) {
	material, err := embeddedTrustedMaterial()
	if err != nil {
		t.Fatal(err)
	}
	if len(material.FulcioCertificateAuthorities()) == 0 {
		t.Error("embedded trusted root has no Fulcio certificate authority")
	}
	if len(material.RekorLogs()) == 0 {
		t.Error("embedded trusted root has no Rekor log")
	}
	if len(material.CTLogs()) == 0 {
		t.Error("embedded trusted root has no CT log")
	}
	if len(material.TimestampingAuthorities()) == 0 {
		t.Error("embedded trusted root has no timestamping authority")
	}
}

func TestBundleURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json": "https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json.sigstore.json",
		"https://mirror.example.com/version.json?x=1#frag":                            "https://mirror.example.com/version.json.sigstore.json",
	}
	for in, want := range cases {
		if got := bundleURL(in); got != want {
			t.Errorf("bundleURL(%q) = %q, want %q", in, got, want)
		}
	}
}
