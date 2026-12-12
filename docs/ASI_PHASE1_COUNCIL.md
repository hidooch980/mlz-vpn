# ASI Phase 1 — Recommendation-only Decision Council

`EvaluateEvidence` is a deterministic policy boundary, not an agent executor.

- Any missing, stale, or conflicted required evidence yields `DATA_UNTRUSTED`.
- A fully evidenced down state yields `INVESTIGATE`, never an automatic reconnect.
- A fully evidenced up state yields `NO_ACTION`.
- All other states yield `OBSERVE`.
- The result contains stable reason codes, not shell commands or free-form prompts.
- No decision invokes the orchestrator, starts a probe, changes routes/DNS, or
  modifies tunnel state.

The current runtime adapter intentionally does not populate DNS or route
observations, so its live output remains `DATA_UNTRUSTED` until reviewed,
independent read-only adapters are implemented. The council is deliberately
fail-closed.
