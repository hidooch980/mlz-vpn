# Quality assurance plan

Record commit, build, operating system, device, expected result, actual result and evidence for each test.

| ID | Test | Acceptance |
|---|---|---|
| QA01 | Installation and removal | No crash or leftover sensitive data |
| QA02 | Invalid certificate | Rejected |
| QA03 | Invalid update signature | Rejected |
| QA04 | Permission denied | Safe failure |
| QA05 | RTL and accessibility | Readable, accessible UI |
| QA06 | Application lifecycle | No crash |
| QA07 | Diagnostic logs | No secrets or personal browsing history |
| QA08 | Resource consumption | Measured and reviewed |

Run on supported Android and Windows versions. Stable release requires reviewed evidence.

## Ordered security and quality acceptance gates

| Gate | Evidence required | Acceptance |
|---|---|---|
| G01 | CI runs 418, 427, 439, 442 | All four jobs in each run passed (historical baseline) |
| G02 | Merged Android release manifest | Backup policy and component permissions reviewed |
| G03 | FileProvider negative tests | Unrelated private files cannot be shared |
| G04 | TLS negative tests | Invalid, expired and mismatched certificates rejected |
| G05 | Release signer evidence | Trusted release certificate; reject unsigned/debug artifacts |
| G06 | Dependency and secret scan reports | No unresolved known high/critical findings |
| G07 | UI accessibility and lifecycle test records | No blocking defects |
| G08 | Authorized device and installer QA | Recorded results for supported platforms |
| G09 | Independent review | Maintainer approval with evidence; no unresolved release blockers |

Only G01 has historical passing evidence. All other gates remain open until independently verified. Do not publish based solely on CI success.

## Detailed acceptance evidence matrix

| Gate | Additional required checks |
|---|---|
| G01 | Record exact tested commit, test failures and regression results |
| G02 | Inspect merged release manifest and verify denied permissions fail safely |
| G03 | Verify unrelated private files are inaccessible and URI grants are limited |
| G04 | Reject expired, untrusted and hostname-mismatched certificates |
| G05 | Reject tampered, unsigned and incorrectly signed update artifacts |
| G06 | Review dependency advisories, licenses and secret exposure reports |
| G07 | Check RTL, light/dark themes, text scaling and screen reader labels |
| G08 | Record install/uninstall, lifecycle, crash, memory and battery observations |
| G09 | Record independent reviewer, unresolved defects and release decision |

For every check record PASS, FAIL, BLOCKED or NOT RUN, evidence, tested revision and retest outcome. Historical CI success is not a substitute for artifact or device evidence.
