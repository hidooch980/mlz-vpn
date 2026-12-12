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

## Android platform interface selection

The Android libbox platform adapter consumes a Kotlin snapshot from
`ConnectivityManager` and `NetworkInterface`. The snapshot's default
interface is selected only from the app-visible `ConnectivityManager.activeNetwork`
when that network is eligible and has an interface name. The Kotlin collector
does not promote the first enumerated interface when that evidence is absent.

The Go platform adapter likewise does not substitute an arbitrary addressed
interface when the snapshot has no authoritative default. Its monitor remains
active and waits for a later snapshot that identifies a default interface.
This avoids silently telling the dataplane that an arbitrary interface is the
default route.

This is still a platform-integration hint for sing-box, not ASI evidence that
DNS, routing, or transport is healthy. DNS server configuration and interface
presence are not reachability tests. No active probes or network mutations are
performed by this adapter. Device validation is still required, especially
when Android VPN routing and per-app bypass affect which network is visible to
the application.

## Mobile status bridge

The Go mobile API exposes `GetASIStatusJSON`, and the Android reflection
bridge exposes it as `asiStatus()`. The response is explicitly marked
`recommendation_only` and `read_only`; it contains the normalized runtime
snapshot and the deterministic council recommendation.

The endpoint does not execute probes, change DNS/routes/firewall, or control
the VPN. Until independent DNS, route, and transport observers are integrated,
a normal runtime response is expected to remain `DATA_UNTRUSTED`. A zero
uninitialized latency counter is not treated as a measured zero-millisecond
sample. The Flutter presentation layer has not yet been connected to this
bridge, and Android device behavior remains unverified.

The Android MethodChannel exposes `getAsiStatus`, and
`AndroidEngineBridge.getAsiStatus()` provides a Dart accessor for the JSON
response. This is a bridge/API integration only: no ASI dashboard or periodic polling
has been added. The shared `EngineBridge` contract now exposes the same
read-only accessor on Windows and Android. Windows serves it through the
authenticated loopback IPC endpoint `/v1/asi/status`; Android uses the
MethodChannel and Go mobile API. Both return `DATA_UNTRUSTED` until independent
DNS, route, and transport evidence is available. The Android fallback response
uses the same top-level response shape when the native core is not initialized.
Windows and Android device behavior remain unverified.
