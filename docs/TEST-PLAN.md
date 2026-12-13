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
