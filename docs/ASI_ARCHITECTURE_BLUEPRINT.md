# ASI Architecture Blueprint for MLZ VPN

**Status:** Architecture proposal / source documentation only  
**Version:** 1.0  
**Branch:** `feat/asi-architecture-v1`  
**Scope:** Windows and Android VPN client; no hosted control plane required.

## 1. Terminology and truth boundary

"ASI" in this project means an **ASI-oriented, adaptive, multi-agent control architecture**. It is an engineering direction, not a claim that the software is artificial superintelligence. No current model, agent count, or automation loop establishes superhuman general intelligence.

The first deliverable is a safe, testable autonomous network-operations assistant. It must remain useful without a cloud LLM, external account, paid API, or permanent internet access.

## 2. Design goals

1. Improve connection reliability through evidence-based diagnosis and bounded recovery.
2. Select among installed and verified transports using measured, fresh observations.
3. Explain every recommendation with evidence, confidence, risks, and a rollback path.
4. Keep secrets in OS-protected stores; never place credentials in feeds, logs, analytics, command arguments, or model prompts.
5. Keep the VPN data plane deterministic and separate from AI/planning components.
6. Work offline and degrade safely when models, DNS, telemetry, or optional transports are unavailable.
7. Make all autonomous actions bounded, observable, cancellable, and reversible.

## 3. High-level architecture

```text
 Flutter UI / Windows UI
          |
          v
 ASI Control API  <---- Human approval / policy settings
          |
          v
 Orchestrator & Safety Supervisor
   |        |          |          |
   v        v          v          v
 Observe  Diagnose   Plan       Verify
 Agents   Agents     Agents     Agents
   \        |          |         /
    \       v          v        /
     ---- Evidence & Decision Bus ----
                    |
          Policy / Risk Gate
                    |
       Deterministic VPN Controller
                    |
       Existing Core & Transport Layer
 sing-box | Xray | DNSTT | SSH overlay | approved sidecars
                    |
          OS Network / VPN APIs

 Local encrypted state:
 - append-only decision/audit journal
 - bounded metrics and health history
 - model metadata (no secrets)
 - policy and user-approved preferences
```

The AI plane may recommend and request actions. Only the deterministic controller can execute supported operations, and only after policy validation.

## 4. Core subsystems

### 4.1 ASI Supervisor
- Owns agent lifecycle, deadlines, cancellation, concurrency limits, and health.
- Prevents recursive agent loops and duplicate recovery actions.
- Uses a finite-state machine: `IDLE -> OBSERVING -> DIAGNOSING -> PLANNING -> POLICY_CHECK -> EXECUTING -> VERIFYING -> COMPLETE/ABORTED`.
- Enforces a global action budget per recovery episode.

### 4.2 Network Digital Twin
A local, continuously refreshed model of the current device/network state:
- interface and VPN state;
- DNS resolver reachability and latency;
- transport process health;
- handshake / tunnel / route / DNS probe outcomes;
- last known good configuration;
- platform capabilities and permissions.

Every datum has source, timestamp, expiry, and quality status: `VALID`, `STALE`, `MISSING`, or `CONFLICTED`. Never infer a live server, country, IP, ping, or broker/endpoint availability without a real observation.

### 4.3 Specialist agents
Agents are constrained workers, not independent privileged daemons.

| Agent | Responsibility | Allowed output |
|---|---|---|
| A1 Network Observer | Collect local network and tunnel facts | typed observations |
| A2 DNS Analyst | DNS resolution, timeout and leakage diagnosis | diagnosis + evidence |
| A3 Transport Analyst | Compare installed transport health | ranked candidates |
| A4 Route Analyst | Detect route, MTU and split-tunnel issues | diagnosis |
| A5 Security Guardian | Host-key, certificate, permission and secret-flow checks | veto / security findings |
| A6 Reliability Engineer | Detect crashes, restart loops and resource leaks | bounded recovery proposal |
| A7 Performance Analyst | Latency, throughput and battery trade-offs | measured comparison |
| A8 Configuration Engineer | Produce schema-valid config proposals | diff, never direct write |
| A9 Red Team | Challenge assumptions and identify unsafe paths | adversarial findings |
| A10 Decision Council | Reconcile evidence and issue one recommendation | signed decision record |

A specialist cannot override the Security Guardian or policy gate. The council cannot manufacture missing evidence.

### 4.4 Evidence and Decision Bus
Every observation and decision is a typed record:
- event ID and correlation ID;
- agent and component version;
- observation time and expiry;
- source and measurement method;
- confidence and limitations;
- proposed action and expected effect;
- risk level and rollback instructions.

No passwords, private keys, access tokens, raw credential payloads, or sensitive user content may enter this bus.

### 4.5 Policy and Risk Gate
Default policy:
- Allow read-only diagnostics automatically.
- Allow low-risk, reversible recovery only from a fixed allowlist (for example, restart a crashed local sidecar once).
- Require explicit user approval for changing DNS, routes, firewall rules, certificates, host-key pins, credentials, or persistent transport preferences.
- Never silently disable certificate/host-key validation.
- Never install, download, or execute an unverified binary.
- Never spend money, subscribe, publish, or contact third parties.
- Enforce cooldowns, retry caps, resource ceilings, and a global stop switch.

### 4.6 Deterministic VPN Controller
Existing engine remains authoritative for:
- core lifecycle and single TUN ownership;
- config validation and application;
- transport startup and shutdown;
- process supervision and secret cleanup;
- route and DNS operations.

AI agents do not receive raw shell, arbitrary process execution, or unrestricted filesystem access.

### 4.7 Local Model Runtime (optional)
Use a tiered design:
1. Deterministic rules and state machines (always available).
2. Small local model for classification and summarization (optional).
3. Larger local model only when device capability permits.
4. Cloud inference is not required and is disabled by default.

All model output is untrusted input. Validate against strict schemas and policy. Model unavailability must not interrupt an existing tunnel.

## 5. Safety invariants

- Single owner of the TUN interface.
- No secrets in logs, feed JSON, model context, crash reports, command line, or telemetry.
- SSH host-key pinning is mandatory when SSH overlay is selected.
- Raw DNSTT TCP is never represented as a SOCKS proxy.
- No transport becomes selectable until its executable/adapter, version, hash/signature, config, lifecycle, and tests are verified.
- Fail closed on missing credentials, missing pin, malformed config, or unverifiable binary.
- Recovery is idempotent and bounded.
- Every state-changing action has preconditions, timeout, postconditions, and rollback.
- User can stop automation immediately.
- No claim of device verification without recorded device test evidence.

## 6. Integration boundaries

Proposed packages (names are targets, not claims that code already exists):

```text
engine/pkg/asi/
  supervisor/       lifecycle, finite-state machine, budgets
  agents/           specialist interfaces and implementations
  observe/          network and engine observation adapters
  evidence/         typed evidence records and quality/expiry
  council/          decision aggregation and dissent
  policy/           allowlists, approvals, risk gate
  controller/       narrow commands to existing orchestrator
  journal/          append-only local audit records
  model/            optional local inference interface
  simulation/       deterministic fault and network simulation
```

The ASI layer must depend on narrow interfaces from the existing orchestrator. The existing VPN engine must not depend on an LLM or the ASI layer to establish or maintain a tunnel.

## 7. API contract (initial)

Read-only:
- `GetNetworkSnapshot()`
- `GetTransportHealth()`
- `GetRecentEvidence(limit)`
- `ExplainLastDecision()`

Proposal:
- `ProposeRecovery(snapshotID)`
- `ValidateConfigProposal(proposalID)`

Controlled execution:
- `RequestActionApproval(actionID)`
- `ExecuteApprovedAction(actionID)`
- `CancelRecovery(correlationID)`

Every API returns structured status, evidence references, and a stable error code. No API accepts credentials or arbitrary shell commands.

## 8. Delivery plan and exit criteria

### Phase 0 — Architecture and threat model
- [x] Define control/data plane separation.
- [x] Define agent roles, evidence schema principles, policy gate and safety invariants.
- [ ] Review against current repository APIs and threat model.

### Phase 1 — Read-only observability
- [ ] Implement typed network snapshot and observation expiry.
- [ ] Add deterministic diagnostics and structured evidence.
- [ ] Add tests for stale, missing, and conflicting measurements.
- Exit: no network mutation; repeatable tests on Windows and Android CI.

### Phase 2 — Decision council (recommendation only)
- [ ] Add specialist interfaces and bounded execution.
- [ ] Add evidence-backed ranking and dissent recording.
- [ ] Add deterministic baseline so the feature works without an LLM.
- Exit: every recommendation is reproducible from captured evidence.

### Phase 3 — Policy-gated recovery
- [ ] Add explicit action allowlist and approval workflow.
- [ ] Add idempotency, cooldowns, cancellation, rollback and audit.
- [ ] Add fault-injection tests for process exit, DNS outage and network changes.
- Exit: no action outside allowlist; recovery is bounded and reversible.

### Phase 4 — Optional local intelligence
- [ ] Evaluate local model feasibility separately for Windows and Android.
- [ ] Add strict schema validation and prompt/data minimization.
- [ ] Benchmark memory, CPU, battery, latency and offline behavior.
- Exit: tunnel remains independent of model runtime; no sensitive data leaves device.

### Phase 5 — Device and adversarial validation
- [ ] Windows real-device tests.
- [ ] Android real-device tests across network handover and process death.
- [ ] DNS -> DNSTT -> pinned SSH -> authenticated SOCKS -> sing-box end-to-end test.
- [ ] Red-team secret leakage, host-key mismatch, replay, race and cleanup tests.
- Exit: signed test report with device/OS/build identifiers and reproducible evidence.

## 9. Metrics and reporting

Report separately:
- architecture coverage;
- source implementation;
- unit/integration CI;
- platform build;
- emulator validation;
- physical-device validation;
- operational/production verification.

Do not collapse these into one percentage. A green build is not proof of a working tunnel or ASI capability.

## 10. Explicit non-goals for v1

- No self-modifying code or autonomous source changes.
- No unrestricted shell or arbitrary command execution.
- No autonomous credential rotation or host-key changes.
- No autonomous binary download or plugin installation.
- No cloud dependency, account, subscription, or paid API.
- No claim of actual artificial superintelligence.

## 11. Initial decision

Adopt a **local-first, safety-supervised, multi-agent architecture**. Build observation and evidence first, then recommendation, then narrowly allowlisted recovery. Keep the current VPN data plane independent and stable throughout.


## Platform observer implementation status (December 2026)

### Windows
- `WindowsNetworkObserver` is a read-only observer registered in the Windows IPC status path.
- It queries the active IPv4 and IPv6 default-route tables and the DNS-server configuration associated with the selected default-route interface through fixed PowerShell NetTCPIP cmdlets.
- It emits `route_state=up/down` based on the presence of a Windows IPv4 or IPv6 default route. This is route configuration evidence, not proof that packets traverse the VPN tunnel. It deliberately emits DNS `unknown`. A configured resolver is not proof of reachability, and a generic system lookup may be answered by the local hosts file rather than DNS.
- The fixed PowerShell executable is resolved from the protected Windows SystemRoot path. The query is bounded by a two-second default timeout and a 16 KiB output limit. It does not change routes, DNS, firewall, or VPN state.

### Android
- Kotlin's existing `ConnectivityManager.activeNetwork` snapshot is now ingested by the Go mobile API into the ASI evidence registry.
- A non-empty authoritative active interface name and positive interface index produce `route_state=up`. Missing default-network information remains `unknown`.
- DNS remains `unknown` even when resolver addresses are configured. Resolver configuration is not a DNS health test.
- Evidence expires after 30 seconds and is refreshed by the existing platform network callback. No route or DNS mutation is performed.

### Shared status behavior
- Windows IPC merges runtime and live platform snapshots. Conflicting independent observations become `CONFLICTED`.
- Android status merges its latest platform registry snapshot with orchestrator state.
- Both platforms remain recommendation-only. Missing transport proof remains `MISSING/unknown`; neither observer reconnects, changes DNS, or edits routes.

### Device validation gate
CI tests validate compilation, pure-Go evidence semantics, archive extraction, and lock behavior. They do not prove a real tunnel's traffic path. Physical validation is still required on Windows and Android:
1. Capture baseline route and DNS configuration while disconnected.
2. Connect the VPN and verify the OS default route, tunnel interface, and actual egress path independently.
3. Resolve a controlled test hostname through the configured resolver and record success/failure, latency, and whether the query traversed the tunnel. Do not mark DNS healthy from server configuration alone.
4. Disconnect and verify the TUN descriptor/interface and owned processes are released, then confirm normal default routing returns.
5. Switch Wi-Fi to cellular (Android) and change adapters (Windows); verify observer freshness and default-interface changes without arbitrary interface fallback.
6. Interrupt the network during an active session; verify stale evidence expires, the council returns DATA_UNTRUSTED/INVESTIGATE, and no autonomous route/DNS mutation occurs.
7. Repeat with airplane mode, DNS unavailable, no default route, and process termination. Preserve logs with secrets and raw DNS payloads excluded.

No physical Windows or Android device run has been performed by this repository automation. Do not label these scenarios device-tested or production-verified until their results are attached.
