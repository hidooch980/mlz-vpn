# Emergency Transport Suite — Implementation Plan

Status: implementation and security-gate record. This document distinguishes source changes from CI, device, and production verification.

## Product scope

The requested connection methods are:

1. MASQUE
2. WireGuard
3. WARP-on-WARP (WoW)
4. Psiphon
5. Tor
6. SHARD
7. Foxy
8. Lantern
9. DNS Tunneling, with profiles for DNSTT, StormDNS, MasterDNS, CottenDNS, Soar, VayDNS and NoizDNS.

DNS Tunneling is an emergency/last-resort mode for severely restricted networks. It is not a general-purpose high-throughput mode. The UI must warn about high latency, low throughput, resolver dependency and the need for a valid server-side tunnel configuration. The application must never imply that DNS tunneling works without a reachable resolver and a correctly delegated tunnel domain/server. Plain UDP DNS mode is trivially detectable; DoH/DoT encrypt DNS contents but do not make tunnel use undetectable because timing and traffic-volume metadata remain observable. Never promise censorship resistance or guaranteed connectivity.

## Current repository evidence (baseline: main)

- The repository already has a DNSTT sidecar command adapter and user-owned DNSTT settings (domain, 64-hex public key, resolver type/address, optional SOCKS credentials).
- The DNSTT sidecar is catalogued as a Windows-style bundled executable. It has no Android native library entry.
- Android currently filters feed nodes to the sing-box dataplane and its runner explicitly rejects Xray. It does not currently run the DNSTT sidecar.
- The sidecar catalog contains entries for Psiphon, Tor/Arti and Lantern, but catalog presence is not proof of working integration, packaged binaries, valid configuration, or successful end-to-end tunnel operation.
- No SHARD core kind or verified SHARD adapter is present in the inspected model/catalog.
- The orchestrator's documented emergency chain is WARP → Psiphon → Tor; it does not yet represent the full nine-method selector requested here.

## Protocol identity and adapter boundaries

Do not implement these names as aliases of DNSTT. Each DNS implementation has its own wire protocol, client/server compatibility, configuration format and lifecycle.

| DNS method | Required adapter boundary | Important integration notes |
|---|---|---|
| DNSTT | DNSTT client process or audited embedded Go adapter | Domain + server public key + resolver; validate the upstream client and pin the release artifact |
| StormDNS | StormDNS-compatible client | Must be interoperable with StormDNS server; separate profile parser and health check |
| MasterDNS | MasterDNS-compatible client | Preserve account/key and tunnel-zone semantics; do not assume DNSTT compatibility |
| CottenDNS | CottenDNS client | Verify upstream lineage, compatibility and license; do not silently substitute MasterDNS |
| Soar | Soar client/runtime | Independent multipath protocol; resolver pool and per-path health/MTU handling |
| VayDNS | VayDNS client/runtime | Separate KCP/DNS profile and tuning; test resolver behavior |
| NoizDNS | NoizDNS-compatible client | Verify exact upstream implementation and DPI-evasion mode; do not relabel plain DNSTT as NoizDNS |

SSH is an optional application-layer overlay for the methods explicitly requested with (+SSH): Soar, DNSTT, VayDNS and NoizDNS. The chain must be DNS transport → authenticated local tunnel endpoint → SSH client → loopback SOCKS/forward. It must not be presented as native SSH support in the DNS protocol. SSH host-key verification is mandatory; credentials/private keys must be stored using platform secure storage and never logged or placed in process command-line arguments.

## DNSTT data-path clarification

The upstream `dnstt-client` is a TCP port forwarder, not a SOCKS5 server. Its local listener carries an opaque TCP byte stream to the remote TCP target. Therefore:

- **DNSTT → remote SOCKS proxy:** valid when the server-side DNSTT target is an actual SOCKS proxy. The SOCKS handshake from sing-box is transported unchanged through the DNSTT byte stream; the configured SOCKS username/password authenticate to that remote proxy.
- **DNSTT → SSH server:** the local DNSTT port is an SSH TCP endpoint, not a SOCKS endpoint. Start an SSH client against that local port, verify the server host key, and expose a separate authenticated local SOCKS listener with SSH dynamic forwarding (`ssh -D`). Sing-box must chain to the SSH-created SOCKS listener, not directly to the DNSTT TCP port.
- **DNSTT → arbitrary TCP service:** expose it only as a TCP forward; do not label it SOCKS or HTTP.
- The generic sidecar TCP-listener readiness check proves only that a local port accepted a TCP connection. It does not prove DNS queries reached the tunnel server, that the remote proxy authenticated, or that end-to-end traffic works. Keep protocol-level and external connectivity checks as separate gates.
- User DNSTT settings may contain remote SOCKS credentials. The file writer requests mode `0600` and now reapplies it on every save, but Unix permission bits do not establish a Windows DACL. Because the current DNSTT sidecar is Windows-only, verify that the cache directory inherits a user-restricted ACL (or add an explicit per-user DACL) before treating stored credentials as production-protected.

This distinction is mandatory for every future DNS adapter: describe whether its local endpoint is raw TCP, SOCKS5, HTTP, or TUN, and only chain it into a matching sing-box outbound.

## Advanced configuration model

A DNS profile should support, where the upstream protocol allows it:

- Profile name, protocol ID, server domain/zone, public key or account material, and optional SSH overlay.
- Resolver pool: system resolver or explicit IP:port entries; UDP/TCP/DoT/DoH only when supported by that client.
- Resolver selection: manual, latency-ranked, round-robin or failover; bounded concurrency and per-resolver health state.
- Connection timeout, query timeout, retry budget, keepalive/idle timeout, maximum in-flight queries, MTU/frame size, and optional redundancy/FEC only when supported upstream.
- SSH host, port, username, authentication method, pinned host key, keepalive, and local SOCKS/forward port.
- Explicit validation before save and before launch; secrets redacted from diagnostics and exported profiles.
- Emergency-mode warning, expected performance warning, and a one-tap return to the normal connection strategy.

Do not expose unsupported knobs as functional settings. Each field must be tied to a client capability and validated against its protocol's allowed range.

## Shared runtime contract

Each adapter must implement a common lifecycle:

1. Validate profile and required secrets.
2. Resolve and verify the exact bundled client/runtime (pinned version and SHA-256); no PATH lookup or unverified download in elevated mode.
3. Allocate a loopback-only local endpoint with authentication where applicable.
4. Start the DNS client and wait for an explicit readiness signal.
5. If requested, start SSH only after the DNS transport is ready; verify the SSH host key.
6. Route the application traffic through the resulting local endpoint under the single existing sing-box TUN owner.
7. Monitor resolver/path health, tunnel liveness, byte counters and last successful DNS response.
8. On failure, stop SSH first, then the DNS process; close listeners and release ports. Never leave an unauthenticated or orphaned local proxy.
9. Report precise states: Not Implemented / Source Implemented / CI Built / CI Tested / Android Device Tested / Server Deployment Required / Production Verified / Blocked.

## Nine-method inventory and current evidence

| Method | Baseline implementation evidence | Work still required |
|---|---|---|
| MASQUE | Architecture references usque; catalog entry exists | Verify packaged binary, adapter, account provisioning, Android support and end-to-end tests |
| WireGuard | sing-box protocol support exists | Verify actual node parsing, platform route handling and live tests |
| WARP-on-WARP | No complete nested-WARP chain verified | Define supported nesting model, loop prevention, MTU and independent health checks |
| Psiphon | Fallback sidecar/config code exists | Verify release packaging, pinned binary, readiness, platform parity and live connectivity |
| Tor | Arti/Tor fallback code and bridge config exist | Verify packaged runtime, bridge freshness, Android support and leak tests |
| SHARD | No verified core/adapter in baseline | Identify authoritative upstream, protocol/API, license, binary provenance and server compatibility |
| Foxy | No verified core/adapter in baseline | Identify authoritative upstream, account model, protocol/API, license and supported platforms |
| Lantern | Catalog entry exists | Verify exact upstream client, launch args, binary, license, readiness and actual data path |
| DNS Tunnel | DNSTT only, Windows-sidecar oriented | Add separate adapters/profiles for all requested DNS families and platform-specific runtimes |

## Reference project and licensing boundary

The feature list is also present in the user's reference project, [MSN-GUARD](https://github.com/mbm110/MSN-GUARD). Its repository declares **AGPL-3.0**. Its README documents SHARD and Foxy as app-specific integrations, with dedicated implementation directories, rather than identifying a broadly standardized third-party client API. Use it only as a behavior/feature reference unless the user separately approves an AGPL-compatible licensing decision. Do not copy or port its source, binaries, assets or implementation details into this GPL-3.0 project by assumption.

Upstream metadata must be checked per exact source and release:
- MasterDnsVPN declares MIT in its repository metadata.
- Soar declares Apache-2.0 in its repository metadata.
- VayDNS declares CC0-1.0 in its repository metadata.
- StormDNS describes itself as a derivative of MasterDnsVPN and says it preserves MIT terms; verify the exact checked-out LICENSE and source revision before bundling.
- CottenDNS's README states MIT, while GitHub repository metadata reports no recognized license and identifies the repository as a fork. Treat redistribution as **blocked pending exact LICENSE-file review and maintainer provenance confirmation**.

The repository's own GPL-3.0 obligations and every upstream license/notice must be reconciled before any client is bundled. A permissive upstream license does not remove the need to preserve attribution and notices.

## Security and reliability gates

- No bundled server endpoints, fabricated resolver reachability or claims of nationwide availability.
- Do not silently fall back from one protocol to another if the user selected a specific profile; explain the reason and ask/require an explicit fallback policy.
- Keep all DNS tunnel listeners on loopback. Any LAN exposure requires separate authenticated sharing controls.
- Rate-limit local control endpoints and redact domains, keys, passwords and SSH secrets from logs where appropriate.
- Test malformed profiles, invalid keys, DNS truncation, resolver blocking, packet loss, replay, timeout, cancellation, rapid reconnect and process crash.
- Test DNS leak behavior and IPv4/IPv6 routing on physical Android devices and Windows networks. CI alone cannot prove this.
- Verify licenses and notices before bundling each upstream client. Do not copy upstream binaries or code without checking their exact license and redistribution terms.
- Never claim production-ready or usable in an internet shutdown solely because a client starts successfully.

## Delivery sequence

1. **Inventory and provenance:** identify authoritative upstream repositories, exact release tags/commits, licenses, supported OS/ABIs, config formats and server requirements for every requested client.
2. **Adapter contract:** implement typed profile models, validation, secret handling, lifecycle and readiness tests.
3. **DNSTT hardening:** finish the existing adapter and its Windows release packaging; add explicit Android feasibility assessment rather than assuming a desktop executable can run on Android.
4. **DNS protocol adapters:** integrate and test Soar, VayDNS, NoizDNS, MasterDNS, StormDNS and CottenDNS independently. Do not merge protocol identities.
5. **SSH overlay:** add the optional, host-key-verified SSH chain for the four requested profiles.
6. **Other transport audit:** validate MASQUE, WireGuard, WoW, Psiphon, Tor, SHARD, Foxy and Lantern individually.
7. **UI and orchestration:** expose only adapters that pass build and runtime gates; show emergency warnings and truthful platform availability.
8. **Verification:** Go tests, Windows CI, Android AAR/APK build, device tests, DNS leak tests, network-loss/reconnect tests and release artifact hash verification.

## Explicit non-goals

- No promise of high speed for DNS tunneling.
- No promise that any method bypasses every carrier or national network restriction.
- No default third-party tunnel server or hard-coded user credentials.
- No VPN-on-VPN/WARP-on-WARP chain without a tested route and MTU model.
- No claim that Windows CI validates Android TUN or that an emulator validates Iranian carrier networks.


## Branch implementation notes

- The development branch now makes sidecar startup fail closed when a selected sidecar cannot start or returns an empty local endpoint; it no longer silently falls through to a direct sing-box route.
- The generic process sidecar now waits for process exit during shutdown and gates success on loopback TCP readiness. This is a transport-level check only, as clarified above.
- New unit tests cover listener readiness, timeout and early process exit. They have not yet been executed by GitHub Actions on this branch.

## Follow-up security audit — 2026-12-12

This section records a source inspection of branch `feat/emergency-transports-dns-suite` at `37c60f32e20521d21b7da8342abf0d8db1a03378`. It is an audit note, not a claim that the listed gates have passed.

### Confirmed source findings

- `engine/pkg/cores/dnstt.go` passes the server public key with `-pubkey`; the key is public material, not the server private key. The optional `utls` profile is passed through as `-utls` without local allow-list validation. Upstream documents this flag and its fingerprint-list syntax; invalid values may still fail only when the child starts.
- The current DNSTT adapter starts only the DNSTT TCP forwarder. No SSH child, SSH client configuration, pinned SSH host-key verifier, or SSH-created SOCKS listener is wired into the sidecar manager/orchestrator. Therefore **DNSTT → SSH → local SOCKS is not implemented** in this branch.
- The current generic sidecar readiness check probes only TCP accept. For DNSTT this does not prove a DNS query/response, authenticated tunnel session, SSH handshake, SOCKS negotiation, or Internet reachability.
- `BuildSidecarCommand(CoreNaiveProxy)` currently places the upstream proxy URL (including username/password when present) in the process argument list. The official NaiveProxy usage documentation supports a JSON config file as an alternative to command-line options. A follow-up should move credential-bearing configuration out of argv, write it with restrictive platform-specific ACLs, and delete it on every exit path.
- `BuildSidecarCommand(CoreBrook)` currently places the Brook password in argv. No safe replacement was adopted in this audit because the exact Brook binary/version and its supported secret-input/config mechanism have not yet been established.
- GOST's generated local SOCKS username/password are also present in its command arguments. They are random per launch, but process-list exposure remains a local confidentiality concern.
- The DNSTT settings file's Unix mode-bit hardening does not establish a Windows DACL. The Windows credential-protection gate recorded above remains open.

### Red-team severity and required action

| Finding | Severity | Required gate |
|---|---|---|
| SSH overlay absent while documentation specifies its intended chain | High (feature gap) | Implement a separate SSH process/client stage with strict host-key pinning; start it only after DNSTT readiness; route sing-box to its distinct SOCKS listener; stop SSH before DNSTT |
| NaiveProxy credentials in argv | High (local secret exposure) | Use the documented JSON config-file mode; protect file and parent directory with verified Windows ACLs; ensure cleanup on startup failure, crash recovery and Stop |
| Brook password in argv | High (local secret exposure) | Verify the exact bundled Brook build's secure config/stdin/secret-file support before changing adapter |
| GOST loopback credentials in argv | Medium (local secret exposure) | Prefer a supported protected config or inherited private channel; otherwise document the local process-inspection risk |
| DNSTT TCP-only readiness | Medium (false-positive readiness) | Add protocol-level DNS/tunnel and downstream SOCKS checks; keep external reachability a separate status |
| Unvalidated `-utls` string | Low/Medium (configuration failure) | Validate against the exact pinned DNSTT release's supported fingerprints and test accepted/rejected values |
| Windows settings ACL unverified | High (stored credential protection) | Verify and enforce per-user ACL on both cache directory and settings file before production use |

### Status after this inspection

- DNSTT TCP forwarder adapter: **Source Implemented**.
- DNSTT → remote SOCKS endpoint: **conditionally usable by design**, only when the server-side DNSTT upstream really is a SOCKS proxy; no end-to-end verification is evidenced here.
- DNSTT → SSH → local SOCKS: **Not Implemented**.
- SSH host-key verification: **Not Implemented** in this path.
- NaiveProxy/Brook/GOST argv secret hardening: **Blocked / Not Implemented**.
- Windows settings ACL: **Blocked / Not Production Protected**.
- CI and Windows/Android runtime verification: **Not Run / Not Verified** for this branch head.

### Source references reviewed

- DNSTT upstream client CLI and uTLS options: https://pkg.go.dev/www.bamsoftware.com/git/dnstt.git/dnstt-client
- DNSTT upstream tunnel and SSH/SOCKS architecture: https://pkg.go.dev/www.bamsoftware.com/git/dnstt.git
- NaiveProxy official CLI and JSON configuration: https://github.com/klzgrad/naiveproxy/blob/master/USAGE.txt
- NaiveProxy official client configuration example: https://github.com/klzgrad/naiveproxy

## Implementation update — protected sidecars and SSH overlay (2026-12-12)

Source changes were made on `feat/emergency-transports-dns-suite`. These are source-level changes only; no Windows/Android device runtime or successful GitHub Actions run is claimed.

### NaiveProxy

- The legacy launcher that placed the upstream URL and password in argv has been removed from `BuildSidecarCommand`.
- The runtime launcher now writes the official NaiveProxy JSON format to a unique file under `<cache>/sidecar-secrets` and passes only the config path as the process argument. The config has logging disabled.
- On Unix-like systems, the directory/file are tightened to 0700/0600. On Windows, the implementation resolves the current user SID with `whoami.exe`, removes inherited ACLs and grants access only to that SID and LocalSystem using `icacls.exe`. Failure to apply the ACL aborts launch.
- The file is deleted as soon as the NaiveProxy listener passes startup readiness, and also on startup failure, explicit Stop and observed child-process exit. A hard application crash/power loss during the short interval before readiness can still leave a protected file behind; stale-file recovery remains a follow-up gate.
- No secret appears in the process command line; the random config filename itself is not a secret.

### GOST

- The upstream GOST v3 documentation confirms `-C -` reads JSON/YAML configuration from stdin, and its configuration schema supports SOCKS5 handler authentication plus a relay connector/TLS dialer. A source helper builds this configuration so local SOCKS credentials are not put in argv.
- **Runtime remains blocked:** the current catalog still classifies GOST as `TierEmbeddedGo`, while this repository has no wired GOST in-process adapter or verified bundled GOST executable. The new stdin launcher cannot be reached through the current `ResolveBinaryPath` path. Do not mark GOST as operational until packaging/adapter provenance and end-to-end tests are added.

### Brook

- The exact upstream CLI source for the reviewed version exposes the client password as the `--password/-p` command flag. No documented stdin or protected secret-file interface was found in the inspected official CLI source.
- The old argv command construction has been removed and the adapter now fails closed with an explicit unsupported-secure-secret-input error. Brook remains unavailable until an audited in-process adapter or upstream-supported secure secret channel is established. Do not move the password to environment variables as a substitute.

### DNSTT → SSH → SOCKS

- The DNSTT sidecar can now optionally request an SSH overlay using `Params["ssh_overlay"]="true"`.
- Non-secret connection metadata: `ssh_host`, optional `ssh_port` (default 22), `ssh_user`, and mandatory `ssh_host_key`. The host-key pin accepts either an OpenSSH `SHA256:` fingerprint or a complete `authorized_keys` public-key line. Empty pins and mismatches fail closed.
- `ssh_host`/`ssh_port` form the logical peer address passed to the SSH library; they do not retarget the DNSTT forward. The DNSTT server-side configuration must already forward to the actual SSH daemon TCP endpoint, and the configured port label must match that endpoint.
- SSH password/private-key material is **not read from feed-node Params**. It must be resolved by a platform implementation of `SSHCredentialProvider`, installed through `Manager.SetSSHCredentialProvider`. The current app has no Windows Credential Manager / Android Keystore provider wired to this interface, so SSH overlay startup currently fails closed until that integration is supplied.
- After DNSTT's local TCP listener accepts connections, the SSH client authenticates through that raw TCP stream. Only after SSH handshake and host-key verification does it expose a separate loopback SOCKS5 listener with generated username/password. The `ProcessSidecar` exposes this SOCKS address and credentials to the existing sing-box SOCKS outbound. It does not expose the raw DNSTT port as SOCKS.
- Shutdown closes the SSH SOCKS listener and SSH client before stopping DNSTT. SSH transport termination also closes the SOCKS listener; active SOCKS handlers are drained.
- The SSH bridge currently implements SOCKS5 CONNECT with username/password authentication; SOCKS UDP ASSOCIATE/BIND are not implemented. DNS tunnel/SSH end-to-end reachability is not proven by TCP-listener readiness.

### Tests added/updated

- Legacy command builder rejects NaiveProxy/GOST/Brook credential-bearing launch paths.
- NaiveProxy JSON config URL-escapes credentials and does not invent authentication.
- GOST stdin JSON config includes local auth without exposing it through argv.
- Brook fails closed.
- SSH pin tests cover SHA-256 fingerprint match/mismatch, authorized_keys parsing and mandatory pin.
- SSH SOCKS test rejects unauthenticated clients.
- Process lifecycle tests cover Stop waiting for child exit, spontaneous child exit and secret-file cleanup.

### Current truthful status

| Item | Status |
|---|---|
| NaiveProxy protected config source path | **Source Implemented**; Windows ACL and runtime tests not run |
| GOST secret-safe config builder | **Source Implemented**; runtime blocked by missing executable/in-process adapter |
| Brook secret-safe launch | **Blocked**; no verified secure upstream secret-input interface |
| SSH host-key pin verifier and authenticated SOCKS bridge | **Source Implemented** |
| SSH secure credential provider | **Interface implemented; platform provider not implemented** |
| DNSTT → SSH → sing-box SOCKS routing | **Partially implemented; fails closed until credential provider is installed** |
| Process Stop/crash cleanup tests | **Source Implemented; not executed** |
| End-to-end DNS → SSH → SOCKS → Internet | **Not Verified** |
| CI / Windows / Android tests | **CI attempted; earlier runs exposed syntax/test issues that were corrected; latest run is queued. Windows/Android runtime remains unverified** |

Official references checked:
- NaiveProxy JSON config and config-file invocation: https://github.com/klzgrad/naiveproxy/blob/master/USAGE.txt
- GOST stdin config and configuration format: https://latest.gost.run/en/getting-started/configuration-overview/
- GOST relay+TLS connector/dialer configuration: https://latest.gost.run/en/tutorials/protocols/relay/
- Brook upstream CLI source: https://github.com/txthinking/brook/blob/master/cli/brook/main.go

### CI trigger adjustment

The engine/app CI workflow now also listens to pushes on `feat/emergency-transports-dns-suite`, so subsequent branch commits can be verified without opening or merging a pull request. This change only enables CI; it does not itself constitute a passing test run.

### CI evidence note

The branch CI workflow was enabled for pushes to this feature branch. Early runs caught (1) a stray closing brace in `sidecars_runner.go`, (2) a brittle NaiveProxy URL assertion, and (3) an incorrect test use of `url.Userinfo.Password`'s return signature. Those source/test defects were corrected in subsequent commits. The latest run for the corrected source is queued; no green result is asserted until that run completes.


## Follow-up security gate — 2026-12-12

The current feature branch has source for protected NaiveProxy configuration, SSH host-key pinning, and an authenticated SSH-created loopback SOCKS endpoint. These are **source-level implementations**, not proof of a working DNS→SSH→SOCKS route.

### Explicitly disabled until evidence exists

- **Brook:** removed from the selectable sidecar catalog. The reviewed CLI path accepts its password through `-p`; no audited stdin/config/library credential path is wired. It must not be re-enabled until a pinned upstream revision exposes a safe secret-input interface and integration tests prove argv/log redaction.
- **GOST:** removed from the selectable sidecar catalog. A JSON config builder exists, but the catalog previously described GOST as embedded while the process launcher only launches verified Tier 2/3 binaries. No GOST runtime was actually packaged or invoked. The builder is not an adapter. Re-enable only after a reproducible official release artifact, platform-specific SHA-256 manifest, license review, and process/protocol tests—or an audited in-process adapter.
- A regression test asserts both adapters remain unavailable through descriptor lookup, binary resolution, and process launch.

### Secure credential-provider status

- **Windows Credential Manager:** not implemented or connected to `Manager.SetSSHCredentialProvider`.
- **Android Keystore:** not implemented or connected to the Flutter/Go engine lifecycle. The current gomobile API has no credential callback contract; a secure implementation must avoid returning secrets to Flutter/Dart, avoid ordinary preferences, and avoid storing plaintext in Go configuration/feed data. Android Keystore-backed encryption with app-private ciphertext storage and a narrowly scoped native-to-engine handoff is the intended design, subject to code review and device tests.
- SSH overlay therefore remains fail-closed when no platform provider is configured.

### Verification status

- Unit tests for catalog exclusion are added, but must be run by CI before being called passing.
- The CI workflow has Ubuntu and Windows Go test/vet jobs, an Android-target Go compile, and Flutter analyze/test. This does not constitute a complete Android APK build or physical-device verification.
- No live DNSTT test server, SSH server host key, Windows device, or Android device session is attached to this change. Consequently DNS/SSH/SOCKS end-to-end, abrupt network-loss, and device resource-cleanup tests remain **not verified**.
- Do not mark the transport production-ready, and do not claim Android Device Tested or Production Verified based on CI alone.

### Acceptance gates still open

1. Implement Windows Credential Manager provider and tests for add/read/update/delete, missing entry, access denied, and process restart.
2. Implement Android Keystore provider in Kotlin, expose only a narrow credential retrieval bridge to the Go engine, and test key invalidation, app reinstall/backup behavior, lock-screen/device credential policy, and process restart.
3. Run a controlled DNSTT server forwarding to a test SSH daemon; pin the server host key; prove wrong-key rejection, authenticated SOCKS access, DNS loss, SSH loss, reconnect, and cleanup.
4. Either ship GOST with an immutable version + per-platform SHA-256 provenance and runtime tests, or keep it disabled.
5. Keep Brook disabled until safe secret injection is demonstrated for the exact pinned client.
6. Obtain green Ubuntu + Windows Go test/vet, Android Go compile, and a real Flutter Android APK build; then run physical-device checks separately.
