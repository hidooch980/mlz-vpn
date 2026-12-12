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

## Latest-value registry (separate from the event bus)

The `EvidenceRegistry` stores the latest normalized observation per
(kind, source) pair. It is intentionally not implemented by appending every
poll to the `EvidenceBus`: normal timestamp changes from periodic refreshes
must not be interpreted as conflicting measurements.

- A newer observation replaces the previous value from the same source.
- Older observations from that source are rejected.
- Fresh independent sources that disagree produce `CONFLICTED`.
- Fresh sources that agree collapse to the freshest observation and remain
  `VALID`; expired sources do not override a fresh observation.
- If all source values have expired, or timestamps are in the future, the newest
  unusable value is reported `STALE`. Future-dated evidence is never treated as fresh.
- The registry limits each observation kind to 64 sources and is in-memory only.
- It does not discover sources, execute probes, infer DNS/route/transport health,
  or connect itself to the VPN orchestrator.

Source identifiers are labels, not cryptographic proof of provenance. Real
Windows and Android adapters still need to supply independently sourced,
read-only observations before the council can make a fully evidenced decision.

## Read-only observer contract

The platform adapter boundary is defined by `asi.Observer` and
`ValidateObserverBatch`. An observer has one stable source identifier and
returns only normalized observations for that source.

The batch validator rejects source mismatches, malformed identifiers,
future-dated observations, duplicate kinds from one observer in a single
batch, and batches larger than the five supported evidence kinds. The
contract is deliberately passive: observers must not run arbitrary network
probes, mutate DNS/routes/firewall, or control VPN cores.

This is an interface and validation boundary, not a Windows or Android
implementation. No production observer is registered yet. In particular,
DNS configuration, route-table presence, VPN service state, and transport
reachability must be measured by separate trustworthy read-only adapters;
a configured interface or selected core alone is not proof of end-to-end
transport health. The council remains fail-closed while required evidence
is missing.
