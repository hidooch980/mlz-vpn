# Test report

Status: PARTIAL EVIDENCE. Manual QA01–QA08 remain unverified.

| Test ID | Commit | Device / OS | Result | Evidence |
|---|---|---|---|---|
| QA01–QA08 | Pending | Pending | Not run | Pending |

Release decision: pending evidence and maintainer approval.

## Automated CI evidence

| Run | Scope | Result |
|---|---|---|
| [418](https://github.com/hidooch980/mlz-vpn/actions/runs/49222200656) | Four automated jobs | Passed |
| [427](https://github.com/hidooch980/mlz-vpn/actions/runs/49222857601) | CI credential hardening | Passed; all four jobs completed successfully |

Automated results do not establish physical-device compatibility, installer signing, privacy compliance or complete security. Stable release remains NO-GO pending evidence.

## CI run 439

All four jobs completed successfully for commit `826e209b80bf096206793bb146f565867b4b9f55`. Evidence: https://github.com/hidooch980/mlz-vpn/actions/runs/49223609034. Physical-device backup behavior and release APK validation remain unverified.

## CI run 442

All four jobs passed for commit `f703646a6b180b86605ac6c527c38f49dca12b31`. Evidence: https://github.com/hidooch980/mlz-vpn/actions/runs/49224092717. This does not verify the final APK signature or physical-device behavior.

## CI run 447

All four jobs passed for commit `5995a53bd2f58172af7deae3809eca4f1fa062ea`. Evidence: https://github.com/hidooch980/mlz-vpn/actions/runs/49225451674. Historical total: 20 successful jobs across five reviewed runs. This does not establish device-level FileProvider security or APK signing validity.
