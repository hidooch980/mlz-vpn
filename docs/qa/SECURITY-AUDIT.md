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
