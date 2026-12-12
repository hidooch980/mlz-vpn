# ASI Phase 1 — Bounded Evidence Bus

The in-memory `EvidenceBus` is a bounded, concurrency-safe journal for
already-normalized observations.

- Capacity is explicit and limited to 1..4096 records.
- Appends validate observations and assign process-local monotonic sequence IDs.
- Oldest records are evicted when capacity is reached.
- Recent reads return copies, ordered oldest-to-newest within the selected newest window.
- Snapshot generation copies data under a read lock and classifies it outside the lock.
- Nil receivers fail safely (append returns a typed error; reads return empty/missing evidence), and sequence exhaustion is rejected rather than wrapping.
- Invalid observations are rejected; there is no raw payload, free-form diagnostic,
  credential, persistence, network probe, or VPN-control API.

This is a process-local evidence buffer, not a durable audit log. A process restart
loses its contents. Sequence numbers are not globally unique and must not be used
as cross-device identifiers. The race detector and CI must validate concurrent use
before claiming runtime verification.
