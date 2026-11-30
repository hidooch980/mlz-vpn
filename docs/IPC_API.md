# Engine control API

The Flutter app talks to the Go engine in two ways:

- **Windows:** a loopback HTTP/JSON API served by `mlz-engine` (`engine/pkg/ipc`).
- **Android:** gomobile functions in `engine/mobile`, called through `MlzCoreBridge.kt`.

Both return the same JSON shapes.

## Authentication (Windows)

Every route requires `Authorization: Bearer <token>`, where the token is the
random value the app passed with `--token`. The server listens on 127.0.0.1 only.

## Errors

Every error reply, whatever the route, has this shape:

```json
{"error": "<english detail>", "code": "<code>", "message_fa": "<persian text for the user>"}
```

`error` stays a plain string so older clients keep working. The UI shows
`message_fa`; `code` is for program logic.

| HTTP | code | meaning |
|-----:|------|---------|
| 400 | `bad_request` | malformed JSON or an invalid field (unknown `tunnel_mode`, `engine_mode`, country code) |
| 401 | `unauthorized` | missing or wrong token |
| 404 | `not_found` | unknown route |
| 405 | `method_not_allowed` | wrong method; `Allow` lists the right ones |
| 409 | `aborted` | `/v1/connect` was cancelled by `/v1/disconnect` or a newer connect |
| 413 | `payload_too_large` | body over 1 MiB |
| 500 | `internal_error` | a handler panicked; the engine keeps running |
| 502 | `upstream_failed` | the network operation failed; for `/v1/connect`, `message_fa` is the engine's exact reason and `status` holds the snapshot |
| 503 | `unavailable` | the engine is not ready |

Android uses the same `error`/`code` fields. Codes specific to Android are
`not_initialized` (the VPN service has not started the engine yet),
`connect_failed`, and `internal_error`, which a recovered Go panic returns
instead of crashing the app. `Connect` also returns `"aborted": true` when the
user disconnected while it was still connecting.

## Timeouts

Each route has a server-side deadline (see `routeTimeouts` in
`engine/pkg/ipc/api.go`), for example 5 s for `/v1/status`, 3 min for
`/v1/connect`, and 3 min for `/v1/diagnostics/heal`. The Dart client
(`app/lib/services/engine_http_client.dart`) uses slightly longer deadlines, so
the engine's own error usually arrives first. GETs are retried once on a
transient failure. POSTs are never retried.

## Routes

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/v1/health` | liveness: `ok`, `api_version`, `version`, `build`, `os`, `state`, `uptime_seconds` |
| GET | `/v1/status` | status snapshot (poll it once a second while connected) |
| POST | `/v1/connect` | `{"tunnel_mode","engine_mode","country":{"auto","code"},"battery_saver"}` |
| POST | `/v1/disconnect` | stops the tunnel and cancels a connect in progress |
| POST | `/v1/test-ip` | exit IP, delay and DNS check |
| POST | `/v1/diagnostics` | the 9-step diagnostics |
| POST | `/v1/diagnostics/heal` | diagnostics plus automatic repair |
| GET/POST | `/v1/lan` | read or change LAN/hotspot sharing |
| POST | `/v1/sync` | force a refresh of the signed feed |
| GET | `/v1/updates` | check for an app update |
| POST | `/v1/download-update` | download and verify an update |
| POST | `/v1/shutdown` | disconnect and exit the engine |

Android exposes the same operations as `mobile.Connect`, `mobile.Disconnect`,
`mobile.GetStatusJSON`, `mobile.Health`, and so on.

## Connection state rules

- Connect attempts run one at a time. A new connect cancels the one in
  progress and waits for it to clean up.
- Disconnect cancels a connect in progress without waiting for it, so the
  Android main thread never blocks. A late "connected" can no longer override
  a disconnect, because the state change and the cancellation check happen
  under the same lock.
- If a connect fails, the Windows system proxy is cleared, so it never points
  at a dead local port.
- Disconnect also clears the last error message and the tunnel's exit IP.
