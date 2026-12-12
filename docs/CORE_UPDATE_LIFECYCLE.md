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

The current sequence writer serializes writers only inside one engine process. The application must enforce a single updater process for a given sequence file; this helper is not a cross-process lock and must not be shared by multiple independently running updater processes. Before enabling multi-process update checks, add and test a Windows-native inter-process lock (or move sequence ownership to a single privileged broker). Keep the sequence file in an application data directory with a restrictive Windows DACL; POSIX-style mode bits alone do not establish that DACL. A future installer must preserve this boundary and fail closed if it cannot establish protected storage.

## Archive extraction gate

Archive extraction is intentionally not implemented. The current signed asset schema authenticates the complete downloaded byte stream but does not declare an archive format, exact member inventory, executable entry point, or per-member size limits. Do not infer ZIP/TAR from a filename or content-type header and do not extract arbitrary archive contents.

Before adding extraction, extend the signed catalog schema (with a versioned compatibility plan) to declare an explicit format and a per-component allowlist of exact relative member paths, file types, and bounded sizes. The extractor must reject absolute and parent-traversal paths, alternate path separators, duplicate/case-fold-colliding names, symlinks, hardlinks, reparse points, device nodes, unexpected members, excessive member counts, oversized expanded data, and decompression bombs. Extract only into a fresh version-specific directory beneath a verified protected install root. Never follow pre-existing junctions or symlinks. Verify all expected files before a separate activation transaction. Until these requirements and Windows-specific tests exist, staged archives remain inert data and are never extracted or executed.
