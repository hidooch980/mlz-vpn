package updater

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

// Keyless release signing: version.json carries no signature field and no
// long-lived release key exists anywhere. The GitHub Actions release job
// signs the exact version.json bytes with cosign using its short-lived OIDC
// identity (Fulcio certificate + Rekor transparency-log entry) and publishes
// the Sigstore bundle next to it as version.json.sigstore.json. The client
// accepts a manifest only if the bundle proves all of:
//
//   - the artifact is byte-for-byte the downloaded version.json,
//   - the signing certificate's SAN is this repository's release workflow
//     running for a version tag (ReleaseWorkflowIdentityRegexp),
//   - the OIDC issuer is GitHub Actions (ReleaseOIDCIssuer),
//   - a Rekor transparency-log inclusion proof verifies, and
//   - a valid observer timestamp (Rekor integrated time / RFC 3161) pins the
//     signature inside the short-lived certificate's validity window.
//
// Any mismatch is fail-closed: the mirror is skipped and, if no mirror
// verifies, the update is refused.
const (
	// ReleaseWorkflowIdentityRegexp is the exact Fulcio SAN identity of the
	// release workflow. A bundle signed by any other workflow, repository,
	// branch, or ref is rejected.
	ReleaseWorkflowIdentityRegexp = `^https://github\.com/hidooch980/mlz-vpn/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$`
	// ReleaseOIDCIssuer is the only accepted OIDC issuer.
	ReleaseOIDCIssuer = "https://token.actions.githubusercontent.com"
	// BundleSuffix is appended to a manifest URL to locate its Sigstore
	// bundle on the same mirror (version.json -> version.json.sigstore.json).
	BundleSuffix = ".sigstore.json"
)

// embeddedTrustedRootJSON is a snapshot of Sigstore's public-good
// trusted_root.json (Fulcio CA, Rekor, CT log, TSA), fetched through
// sigstore-go's TUF client. It is embedded so verification is fully offline
// and never trusts a root downloaded at update time. Refresh it before every
// release with scripts/refresh-sigstore-trusted-root.sh and review the diff;
// see docs/BUILD_AND_RELEASE.md. A stale snapshot fails closed (new Sigstore
// material is rejected), it never silently widens trust.
//
//go:embed trusted_root.json
var embeddedTrustedRootJSON []byte

var (
	trustedRootOnce sync.Once
	trustedRoot     *root.TrustedRoot
	trustedRootErr  error
)

func embeddedTrustedMaterial() (root.TrustedMaterial, error) {
	trustedRootOnce.Do(func() {
		trustedRoot, trustedRootErr = root.NewTrustedRootFromJSON(embeddedTrustedRootJSON)
	})
	if trustedRootErr != nil {
		return nil, fmt.Errorf("embedded Sigstore trusted root is invalid: %w", trustedRootErr)
	}
	return trustedRoot, nil
}

// ManifestVerifier verifies that bundle is a valid keyless signature over the
// exact manifest bytes. The production verifier is VerifyManifestBundle; the
// type exists so tests can inject a fixture verifier instead of a real
// Fulcio/Rekor bundle. Production code must leave it nil.
type ManifestVerifier func(manifest, bundle []byte) error

// VerifyManifestBundle is the production keyless verifier: it parses the
// Sigstore bundle and checks it against the embedded trusted root and the
// pinned release-workflow identity.
func VerifyManifestBundle(manifest, bundleBytes []byte) error {
	if len(manifest) == 0 {
		return fmt.Errorf("update manifest is empty")
	}
	if len(bundleBytes) == 0 {
		return fmt.Errorf("update manifest signature bundle is missing")
	}
	material, err := embeddedTrustedMaterial()
	if err != nil {
		return err
	}
	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleBytes); err != nil {
		return fmt.Errorf("update manifest signature bundle is invalid: %w", err)
	}
	return verifySignedEntity(material, &b, manifest)
}

// verifySignedEntity is the shared policy core. Tests drive it with a
// virtual Sigstore (pkg/testing/ca) so the positive path exercises the real
// certificate, Rekor, timestamp, identity, and artifact checks.
func verifySignedEntity(material root.TrustedMaterial, entity verify.SignedEntity, manifest []byte) error {
	verifier, err := verify.NewVerifier(material,
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1),
	)
	if err != nil {
		return fmt.Errorf("configure Sigstore verifier: %w", err)
	}
	identity, err := verify.NewShortCertificateIdentity(
		ReleaseOIDCIssuer, "", "", ReleaseWorkflowIdentityRegexp)
	if err != nil {
		return fmt.Errorf("configure release identity policy: %w", err)
	}
	if _, err := verifier.Verify(entity, verify.NewPolicy(
		verify.WithArtifact(bytes.NewReader(manifest)),
		verify.WithCertificateIdentity(identity),
	)); err != nil {
		return fmt.Errorf("keyless update manifest verification failed: %w", err)
	}
	return nil
}
