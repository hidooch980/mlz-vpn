# Core update lifecycle

## Supported packaging model

- Windows: independently packaged sidecar executables may be checked and staged by the core-update subsystem.
- Android: core binaries are bundled with the signed application/AAR. A core-only update is unsupported; update the application package instead.

## Security gates

1. Obtain the catalog only from a configured trusted endpoint. Do not invent a release URL or embed a development signing key.
2. Verify Ed25519 signature, schema, sequence, issue/expiry window, component allowlist, platform, HTTPS host allowlist, SHA-256 and exact byte size.
3. Persist the highest accepted catalog sequence in protected local storage before accepting a later catalog. `CoreUpdateService.Check` does this under an OS-backed lock; the production application still does not configure or start the service.
4. Compare the signed release version to a known installed version. Unknown baselines are skipped; equal versions and downgrades are not candidates.
5. Download only to a version-specific staging path. Verify exact size and digest before considering the file staged. Publication must not overwrite an existing destination; callers must use unique versioned paths.
6. Never extract or activate while the VPN is connected. Activation must be a separate transaction with a retained previous binary, health check, and rollback.
7. Do not log secrets, signing material, or credential data.

## Implemented source surface

- `core_manifest.go`: signed catalog validation and anti-rollback input.
- `core_download.go`: public download API requires and verifies a signed v2 manifest, exact component/version/platform match, redirect allowlist, exact size and SHA-256, restricted temp permissions, fsync, and atomic no-replace publication (same-directory hard link). Low-level arbitrary-asset staging is package-private. Existing destination files are never overwritten; unsupported filesystems fail closed.
- `core_plan.go`: forward-only candidate planning for Windows x64/ARM64; requires known installed versions.
- `core_service.go`: bounded catalog fetch, signature/expiry/sequence validation, monotonic sequence plus signed-catalog fingerprint persistence (identical catalog retries are idempotent; same-sequence content substitution and rollback are rejected), and cancellable immediate-plus-periodic recommendation checks.
- Unit tests cover signature tampering, expiry, sequence rollback, URL policy, Android rejection, download integrity, and planner behavior.

## Not yet operational

The periodic checker and sequence-file persistence are implemented as reusable source APIs, but the application does not yet configure or start the checker. A production catalog URL/public key and trusted installed-core inventory are not configured. Windows service/sidecar activation, health-check, rollback, and settings/dashboard integration remain outstanding. The sequence file must be placed in an application data directory whose Windows ACL is restricted to the current user; the generic updater helper does not establish that ACL itself. No binary is installed or replaced by these APIs. Physical Windows validation is required before enabling activation. Android updates remain app-package updates.
## Sequence-state concurrency boundary

The updater service now acquires an OS-backed exclusive lock file beside the sequence file before fetching, validating, planning, and persisting a catalog. The persisted state contains both the monotonic sequence and a fingerprint of canonical signed content, so a failed download can retry the identical catalog without accepting a different catalog at the same sequence. Windows uses LockFileEx; non-Windows test/CI builds use advisory flock. Sequence replacement uses the platform atomic-replace helper so updates work when the sequence file already exists on Windows. The lock is cancellable and must live in the same ACL-restricted application data directory as the sequence file. Direct calls to lower-level sequence helpers remain process-local and are not an alternative public updater entry point. Keep the sequence file in an application data directory with a restrictive Windows DACL; POSIX-style mode bits alone do not establish that DACL. A future installer must preserve this boundary and fail closed if it cannot establish protected storage.

## Archive extraction gate

Archive extraction is implemented only for signed v2 ZIP assets. V1 remains verification-only and must never be extracted. Do not infer ZIP/TAR from a filename or content-type header and do not extract arbitrary archive contents.

The signed v2 schema declares an explicit ZIP format, exact relative file paths, file sizes and SHA-256 digests, plus the executable entry point. The extractor rejects absolute and parent-traversal paths, alternate path separators, duplicate/case-fold-colliding names, symlinks, device nodes, unexpected members, excessive member counts, oversized expanded data and decompression bombs. It requires an existing real destination parent, rejects symlink/reparse traversal, verifies all expected files, then publishes the complete directory with one no-replace rename. Extracted files remain inert until the separate activation transaction.


## Version 2 signed archive contract

```json
{
  "schema": "mlz.core-updates.v2",
  "sequence": 42,
  "issued_at": "2026-12-12T00:00:00Z",
  "expires_at": "2026-12-13T00:00:00Z",
  "components": {
    "sing-box": {
      "version": "1.14.5",
      "platforms": {
        "windows_amd64": {
          "url": "https://github.com/hidooch980/mlz-vpn/releases/download/cores/sing-box.zip",
          "sha256": "<64-hex-archive-digest>",
          "size": 123456,
          "archive_format": "zip",
          "entry_point": "bin/sing-box.exe",
          "files": [
            {
              "path": "bin/sing-box.exe",
              "size": 456789,
              "sha256": "<64-hex-member-digest>"
            }
          ]
        }
      }
    }
  },
  "signature": "<base64-ed25519-signature>"
}
```

The v2 schema signs an explicit ZIP format, a single declared executable entry point, and the exact per-file path/size/SHA-256 inventory. The parser rejects unknown fields, duplicate JSON object keys, trailing JSON values, and excessive nesting. Inventory validation rejects absolute paths, traversal, backslashes, drive syntax, non-normalized names, case-fold collisions, missing entry points, unknown formats, excessive file counts, and expanded-size budgets above 512 MiB.

The current extractor is a staging-only ZIP extractor. It rejects unlisted members, duplicate members, non-regular entries, symlinks/device/socket/pipe entries, mismatched expanded sizes, member digest mismatches, and Windows case-colliding path components. It verifies the complete archive and all members in a private temporary directory, then publishes the complete directory with one same-volume no-replace rename. On Windows this uses `MoveFileEx` without `REPLACE_EXISTING` and with `WRITE_THROUGH`; an existing version directory is never overwritten. It does not execute files. The destination parent must be ACL-restricted and callers must use unique versioned paths.

```text
V1 remains accepted only for legacy catalog verification and inert archive staging.
V2 is required before extraction. No production catalog is currently configured.
```


## Installed inventory and process serialization

- `AcquireCoreUpdateLock` holds an OS-level exclusive lock for the complete catalog-check transaction, preventing two service instances from accepting competing sequence updates concurrently.
- `VerifyInstalledCoreRelease` derives a version only from release metadata supplied by a caller that has already verified the signed catalog, then verifies every expected installed file's exact size and SHA-256 without executing it. It rejects symlinked roots/parents and non-regular files.
- This inventory verifier is a reusable primitive; the application startup inventory provider is not yet wired to it.
- Staging extraction is not an activation transaction. The extractor now publishes complete version directories with a platform no-replace rename. A production activation layer still needs protected-root ACL verification, a concrete disconnected-state gate, and an isolated runtime health check. Activation is not automatically enabled.


## Gated activation primitive (not wired to startup)

`CoreUpdateService.ActivateCandidate` first verifies a signed v2 manifest, monotonic sequence, component, release version, and current Windows architecture. Only sing-box and xray are currently activatable; other signed components can be staged but not switched until their runtime launchers consume active pointers. It then requires a caller-supplied activation gate that acquires an exclusive controller-state lease, verifies the VPN is disconnected, and returns a release function held through the transaction, plus a caller-supplied health check. `Orchestrator.AcquireCoreActivationGate` implements this lease, blocks connect/disconnect and live core restarts during activation, and fails if the lifecycle cannot become idle within ten seconds. It re-verifies the signed per-file inventory, serializes activation with a second OS lock, switches a small per-component JSON pointer containing the version, exact entry-point path, and signed entry-point SHA-256 using an atomic replacement primitive. The elevated launcher reads this pointer and re-hashes the selected executable immediately before launch. The pointer is restored if the health check fails.

This is not yet a production installer:
- the elevated Windows launcher resolves sing-box and xray through the validated active-version pointer and refuses legacy fallback when a pointer exists; Android uses bundled app/AAR cores and does not use this pointer;
- `RecoverCoreActivation` and a durable pending/committed activation journal are implemented and tested; elevated Windows startup invokes recovery for sing-box and xray before constructing the runner;
- `cores.NewCoreHealthCheck` now provides a bounded, isolated `version`-command health check for sing-box and xray, but the update service does not yet invoke activation automatically; a concrete verified catalog and disconnected-state gate are still required;
- protected-root ACL verification and physical Windows device testing remain mandatory.
Do not enable this helper from application startup until these integrations and crash-recovery tests are complete.
