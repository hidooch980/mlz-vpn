# Preliminary security audit

Scope: README, build/release documentation, privacy notice, known issues and CI run 418. This is not a full source or penetration audit.

| Finding | Severity | Status |
|---|---|---|
| Documented fallback without TLS certificate verification | High | Open; require strict validation and negative tests |
| Windows installer documented as unsigned | High | Open; verify publisher signature |
| Privacy data flow and retention unverified | Medium | Open |
| QA mock flag exclusion from production unverified | Medium | Open |
| Physical-device and installer tests absent | Medium | Open |
| Dependency and secret scan evidence absent | Medium | Open |

CI run 418 passed four jobs. Stable release approval remains blocked pending remediation and evidence. No runtime changes made.

## CI credential hardening follow-up

Commit `417f612cb36f32eb142e641503e8f97c3f8c97e2` restricts CI token permissions to contents: read and disables checkout credential persistence. Verification: CI run 427 completed successfully across all four jobs. This confirms automated regression tests passed after the credential hardening changes; it is not a full security audit.

## Release acceptance evidence

- TLS: reject invalid, expired and hostname-mismatched certificates; no insecure fallback.
- Installer: verify publisher signature and integrity.
- Privacy: document actual data collection, retention and deletion; redact credentials from logs.
- Production: demonstrate QA-only flags are excluded.
- Dependencies and secrets: record scan date, scope and remediation status without exposing secret values.
- Release: retain test evidence and require human approval; unresolved high-severity findings block approval.

## Android FileProvider review

The main manifest declares a non-exported FileProvider with URI grants. Its file_paths.xml includes a broad internal files root (`path="."`). This is a potential excessive sharing scope, not evidence of exploitation. Review all URI grant call sites, restrict shared directories to necessary files, and test that unrelated private files cannot be shared. Also verify backup exclusions and the merged release manifest. Status: open.

## Android backup hardening

Commit `09c21608a06b2dc7827a254b0354fe8f7e121585` sets allowBackup=false in the main manifest. Verify the merged release manifest and device-to-device transfer behavior before closing this finding. Existing cloud backups and OEM-specific transfer behavior are not certified by this change.

## Release signing finding

The inspected Gradle configuration permits debug signing as a release fallback when release credentials are absent. Require release signing verification before distribution. Status: open.

## Release signing remediation follow-up

Commit `3044532e9d83c27853656bd2946f9cf053636c59` removes the debug signing fallback. This does not guarantee that unsigned artifacts cannot be generated. Require independent verification of the final APK signer against the trusted release certificate before distribution. Status: partially remediated; release artifact verification pending.

## G03 source review evidence

MainActivity.kt uses FileProvider at two reviewed APK installation call sites, with read URI grants and no write grant observed there. The XML still maps the entire internal files directory. This is a potential excessive exposure surface, not a demonstrated exploit. Review all callers and require negative tests proving unrelated private files cannot be shared. G03 remains open.

## G03 remediation evidence

Commit `5995a53bd2f58172af7deae3809eca4f1fa062ea` removes the broad internal files root from FileProvider. CI run 447 is pending. Device-level negative tests and compatibility review remain required; G03 is not closed.
