# ASI Phase 1 — Read-only evidence foundation

This package is a deterministic, read-only foundation. It does not start, stop,
reconfigure, or otherwise control the VPN runtime.

## Evidence contract

- Only a fixed set of observation kinds is accepted.
- State values are enums; the schema has no free-form diagnostic message field.
- Latency is numeric and must be non-negative.
- Every observation requires a source and an explicit observation/expiry time.
- Unknown kinds and malformed observations are ignored by snapshot construction.
- Missing, expired, and conflicting evidence remain explicit; they are never
  silently converted into a healthy state.
- Conflicting duplicate observations are marked `CONFLICTED`; input order does
  not decide which one wins.

## Current limitations

- This package is not yet wired to the orchestrator or mobile/desktop UI.
- The caller supplies normalized local observations; no live network probes are
  started by this package.
- Source labels are identifiers, not proof of authenticity. Adapters must be
  reviewed before they are trusted.
- This is not an autonomous agent runtime and does not claim ASI capability.

## Test

From `engine/` run:

```sh
go test ./pkg/asi/...
```
