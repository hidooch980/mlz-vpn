# Security policy

Report suspected vulnerabilities privately through GitHub Security advisories if enabled. Do not publish credentials or personal data in issues. Include affected version, impact and reproducible evidence with sensitive data removed.

## Release requirements
- Reject invalid TLS certificates and signatures.
- Verify update integrity and provenance: `version.json` is signed keylessly
  (Sigstore) by the GitHub Actions release workflow; clients pin that exact
  workflow/tag identity and issuer, require a Rekor inclusion proof and a
  valid observer timestamp, and fail closed on any mismatch. No long-lived
  release key exists.
- Scan dependencies and secrets.
- Require successful security regression tests before stable release.

These are acceptance requirements, not a certification of existing builds.
