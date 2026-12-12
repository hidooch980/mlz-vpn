# ASI Phase 1 — Runtime evidence adapter

`CaptureRuntimeSnapshot` maps only state already held by the orchestrator into
the normalized evidence model. It is intentionally passive:

- It performs no network probes and does not read interfaces, routes, DNS, or
  process state.
- It does not import or call the orchestrator and cannot start, stop, or
  reconfigure the tunnel. The caller passes a point-in-time state snapshot.
- Connecting/healing states map to `unknown`, never to healthy.
- Transport health always remains `unknown` in this mapper: selected core plus
  orchestrator connection state is not independent proof that the transport
  itself is healthy or down. A dedicated read-only transport observer is required.
- DNS and route evidence remain `MISSING` until independent, reviewed
  read-only adapters supply them.
- Latency is accepted only from 0 through 600000 ms.
- Evidence expires after the requested TTL, capped at five minutes; invalid
  TTLs use a one-minute default.

This adapter is a data-normalization boundary, not a live health monitor.
