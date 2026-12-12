# Core update lifecycle

## Supported packaging model

- Windows: independently packaged sidecar executables may be checked and staged by the core-update subsystem.
- Android: core binaries are bundled with the signed application/AAR. A core-only update is unsupported; update the application package instead.

## Security gates

1. Obtain the catalog only from a configured trusted endpoint. Do not invent a release URL or embed a development signing key.
2. Verify Ed25519 signature, schema, sequence, issue/expiry window, component allowlist, platform, HTTPS host allowlist, SHA-256 and exact byte size.
3. Persist the highest accepted catalog sequence in protected local storage before accepting a later catalog. The current verifier accepts the caller's last sequence; persistence and the caller are not yet wired.
4. Compare the signed release version to a known installed version. Unknown baselines are skipped; equal versions and downgrades are not candidates.
5. Download only to a version-specific staging path. Verify exact size and digest before considering the file staged. Publication must not overwrite an existing destination; callers must use unique versioned paths.
6. Never extract or activate while the VPN is connected. Activation must be a separate transaction with a retained previous binary, health check, and rollback.
7. Do not log secrets, signing material, or credential data.

## Implemented source surface

- `core_manifest.go`: signed catalog validation and anti-rollback input.
- `core_download.go`: Windows core asset staging with redirect allowlist, exact size, SHA-256, restricted temp permissions, fsync, and atomic no-replace publication (same-directory hard link). Existing destination files are never overwritten; unsupported filesystems fail closed.
- `core_plan.go`: forward-only candidate planning for Windows x64/ARM64; requires known installed versions.
- `core_service.go`: bounded catalog fetch, signature/expiry/sequence validation, monotonic sequence persistence (serialized writes reject rollback), and cancellable immediate-plus-periodic recommendation checks.
- Unit tests cover signature tampering, expiry, sequence rollback, URL policy, Android rejection, download integrity, and planner behavior.

## Not yet operational

The periodic checker and sequence-file persistence are implemented as reusable source APIs, but are not yet wired into application startup. A production catalog URL/public key and trusted installed-core inventory are not configured. Windows service/sidecar activation, health-check, rollback, and settings/dashboard integration remain outstanding. The sequence file must be placed in an application data directory whose Windows ACL is restricted to the current user; the generic updater helper does not establish that ACL itself. No binary is installed or replaced by these APIs. Physical Windows validation is required before enabling activation. Android updates remain app-package updates.
## Sequence-state concurrency boundary

The updater service now acquires an OS-backed exclusive lock file beside the sequence file before fetching, validating, planning, and persisting a catalog. Windows uses LockFileEx; non-Windows test/CI builds use advisory flock. The lock is cancellable and must live in the same ACL-restricted application data directory as the sequence file. Direct calls to lower-level sequence helpers remain process-local and are not an alternative public updater entry point. Keep the sequence file in an application data directory with a restrictive Windows DACL; POSIX-style mode bits alone do not establish that DACL. A future installer must preserve this boundary and fail closed if it cannot establish protected storage.

## Archive extraction gate

Archive extraction is intentionally not implemented. The current signed asset schema authenticates the complete downloaded byte stream but does not declare an archive format, exact member inventory, executable entry point, or per-member size limits. Do not infer ZIP/TAR from a filename or content-type header and do not extract arbitrary archive contents.

Before adding extraction, extend the signed catalog schema (with a versioned compatibility plan) to declare an explicit format and a per-component allowlist of exact relative member paths, file types, and bounded sizes. The extractor must reject absolute and parent-traversal paths, alternate path separators, duplicate/case-fold-colliding names, symlinks, hardlinks, reparse points, device nodes, unexpected members, excessive member counts, oversized expanded data, and decompression bombs. Extract only into a fresh version-specific directory beneath a verified protected install root. Never follow pre-existing junctions or symlinks. Verify all expected files before a separate activation transaction. Until these requirements and Windows-specific tests exist, staged archives remain inert data and are never extracted or executed.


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

The current extractor is a staging-only ZIP extractor. It rejects unlisted members, duplicate members, non-regular entries, symlinks/device/socket/pipe entries, mismatched expanded sizes, and member digest mismatches. It verifies the complete archive and all members in a temporary directory, then reserves a fresh destination with atomic `mkdir` (no replacement) and moves the verified files into that inert staging directory. The destination is visible while those final moves occur, so callers must not inspect or activate it until the function returns successfully. A crash can leave a partial versioned directory that must be quarantined/cleaned; activation inventory verification rejects missing or unexpected files. It does not execute files. The destination parent must be ACL-restricted and callers must use unique versioned paths.

```text
V1 remains accepted only for legacy catalog verification and inert archive staging.
V2 is required before extraction. No production catalog is currently configured.
```


## Installed inventory and process serialization

- `AcquireCoreUpdateLock` holds an OS-level exclusive lock for the complete catalog-check transaction, preventing two service instances from accepting competing sequence updates concurrently.
- `VerifyInstalledCoreRelease` derives a version only from release metadata supplied by a caller that has already verified the signed catalog, then verifies every expected installed file's exact size and SHA-256 without executing it. It rejects symlinked roots/parents and non-regular files.
- This inventory verifier is a reusable primitive; the application startup inventory provider is not yet wired to it.
- Staging extraction is not an activation transaction. A production activation layer still needs protected-root ACL verification, no-replace directory publication on Windows, disconnected-state enforcement, runtime health checks, and automatic rollback. No such activation is enabled by this change.


## Gated activation primitive (not wired to startup)

`ActivateVerifiedCore` is a reusable transaction helper. It requires a caller-supplied activation gate that serializes against connect/disconnect and guarantees the VPN remains disconnected, plus a caller-supplied health check. It re-verifies the signed per-file inventory, serializes activation with a second OS lock, switches a small per-component active-version pointer using an atomic replacement primitive, and restores the previous pointer if the health check fails.

This is not yet a production installer:
- the Windows/Android application launcher does not yet resolve core executables through the active-version pointer;
- `RecoverCoreActivation` and a durable pending/committed activation journal are implemented and tested, but recovery is not yet invoked during application startup;
- the caller-supplied health check has not been wired to a real isolated core process;
- protected-root ACL verification and physical Windows device testing remain mandatory.
Do not enable this helper from application startup until these integrations and crash-recovery tests are complete.
