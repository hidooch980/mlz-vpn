# حالت‌های فیلترینگ و قطعی / Shutdown & filtering modes

این سند توضیح می‌دهد MLZ VPN در هر وضعیت اینترنت ایران چه می‌کند. **همه‌چیز خودکار است**؛
کاربر فقط دکمهٔ «اتصال» را می‌زند. صفحهٔ «عیب‌یابی» فقط برای دیدن وضعیت است.

All of this is automatic. The default UI is a single connect button; the
diagnostics screen only *shows* the detected mode (step `filtering_mode`) and its
optional "fix" button re-runs the clean-IP scan.

Code: `engine/pkg/resilience` (detector, scanner, ordering, supervisor, dnstt
settings) and `engine/pkg/orchestrator/resilience.go` (glue).

## تشخیص خودکار / Detection

Cheap probes, run in parallel with a 7 s hard deadline, using literal IPs so a
poisoned local resolver cannot skew them:

| Probe | Target | Signal |
|---|---|---|
| TCP + TLS (innocuous SNI) | `8.8.8.8` (dns.google), `9.9.9.9`, `94.140.14.14` | generic international reachability |
| TLS with filtered SNI | `8.8.8.8` with SNI `www.youtube.com` | reset while the innocuous SNI works = SNI DPI |
| TLS to CDN edges | Cloudflare `104.16.132.229`, `1.1.1.1`; Fastly `151.101.1.140`, `146.75.0.0` | whitelist signature when only these work |
| UDP/53 | `1.1.1.1:53` (shared with diagnostics `TestUDPReachable`) | UDP egress |
| QUIC | 1200-byte packet with a reserved version to `1.1.1.1:443`; any Version Negotiation reply = UDP/443 works | QUIC |
| DNS poisoning | system resolver for `www.youtube.com` → `10.10.34.x` / private (shared with diagnostics) | DNS hijack |
| Domestic | `aparat.com`, `dns.shecan.ir` (shared with diagnostics) | national network up |

**When it runs:** engine startup, every connect (if the last result is older
than 3 min), every network change (interface fingerprint polling every 5 s on
desktop; Android's `UpdatePlatformNetwork` callback), after a stall or dropped
tunnel, and every 10 min (desktop) / 20 min (Android) while disconnected.
It never runs through a live tunnel: while connected the pre-connect result is
reused, and on failover the tunnel is stopped first.

## حالت‌ها / Modes

### ۱. باز — `open`
TLS با هر SNI و UDP/QUIC کار می‌کند.
Order: Reality → Hysteria2/TUIC → CDN (clean IP) → CDN → TLS → others.

### ۲. مسدودی UDP — `udp_blocked`
TCP/TLS سالم است ولی UDP/QUIC قطع یا محدود است (معمولاً اولین قدم در بحران).
Hysteria2 / TUIC / QUIC go to the **end** of the list; everything rides TCP/TLS.

### ۳. فیلترینگ سنگین DPI — `heavy_dpi`
اینترنت بین‌الملل باز است ولی SNI و DNS فیلتر می‌شوند (وضعیت معمول ایران).
- **VLESS + Reality first** (xtls-rprx-vision flow, uTLS fingerprint; default `chrome`).
- Then CDN-fronted servers on scanned clean Cloudflare IPs, then plain CDN, then TLS.
- sing-box TLS ClientHello fragmentation (`tls.fragment` + `tls.record_fragment`) is
  switched on automatically for non-Reality TLS/CDN nodes. Xray nodes keep their
  existing `fragment-out` chain.
- Background clean-IP scan when the cache is stale.

### ۴. لیست سفید — `whitelist`
اکثر مقصدهای خارجی قطع‌اند و فقط بعضی CDNها (Cloudflare/Fastly) جواب می‌دهند.
- Only CDN-fronted servers, **clean-IP clones first**, then Tor/Snowflake
  (lyrebird/arti feed nodes, or #3's Tor fallback), then the DNS tunnel.
  Other classes are dropped (if the feed has no such servers, the full list is
  kept so the user is never left with zero candidates).
- If nothing is cached for this network, Connect runs a short synchronous scan
  (≤15 s) first; otherwise the scan runs in the background.

### ۵. فقط اینترنت ملی — `intranet`
ارتباط بین‌الملل قطع است. **هیچ هسته یا پروتکلی داخل برنامه نمی‌تواند این را دور بزند.**
MLZ این پیام فارسی را نشان می‌دهد و:
- فقط تونل DNS (اگر کاربر یا فید تعریف کرده باشد) را امتحان می‌کند؛ بعضی
  resolverهای اپراتور در قطعی‌های ناقص هنوز به سرورهای خارجی recursive می‌زنند.
- هر چند دقیقه دوباره می‌سنجد و با برگشت اینترنت خودکار وصل می‌شود.
- راه‌های خارج از برنامه که ممکن است کار کنند: اینترنت ماهواره‌ای (Starlink)،
  سیم‌کارت/اینترنت کشور همسایه در مناطق مرزی، سرور واسط در دیتاسنتر داخلی که
  هنوز به خارج وصل است (ریسک قانونی بالا).

### `unknown`
هیچ مقصدی جواب نداد (آفلاین یا captive portal). Ordering is left unchanged.

## اسکن IP تمیز Cloudflare / Clean-IP scanner

- Samples Cloudflare's published IPv4 ranges (weighted by size, no .0/.255),
  TLS handshake + `GET /cdn-cgi/trace` per IP on 443, then re-tests the best IPs
  on 2053/2083/2087/2096/8443. A hit must come from a Cloudflare edge
  (`Server: cloudflare` or `CF-RAY`).
- SNI/Host = the user's own CDN server domain when the feed has one (whitelists
  are often per-SNI), else `speed.cloudflare.com`.
- Bounded and rate-limited: desktop 160 IPs × 2 attempts, 16 concurrent, 25/s,
  45 s cap; **Android 48 IPs × 1 attempt, 6 concurrent, 8/s, 25 s cap (~70 probes,
  tens of KB)**.
- Ranked by success rate, then mean latency; cached per network in
  `cf-clean-ips.v1.json` for 6 h (Wi-Fi and each operator get their own entry).
- Throttle: never more often than every 30 min (desktop) / 3 h (Android); never
  while connected; on Android with battery saver only when in whitelist mode
  with nothing cached.
- Substitution: every CDN-fronted node (VLESS/VMess/Trojan over WS, gRPC, XHTTP or
  HTTPUpgrade with TLS on a Cloudflare TLS port, or tagged `cdn`/`cloudflare`)
  gets up to 3 clones that dial the clean IP while keeping the original domain
  as TLS SNI and HTTP Host. Originals stay in the list.

## خودترمیمی و بازگشت / Failover and climb-back (supervisor)

- Health check through the tunnel every 30 s (45 s on Android, ×2 with battery
  saver). 3 consecutive failures = **stall**.
- Stall → mark the node bad for 15 min, stop the tunnel, re-detect, rescan if
  needed, reconnect with mode-aware ordering. A second stall within 10 min
  **escalates** the mode (open/udp → heavy DPI → whitelist), which pushes the
  chain down to CDN/clean IP → (#3: WARP → Psiphon) → Tor → DNS tunnel.
- Tunnel dropped while the user still wants it → reconnect with backoff
  20 s → 40 s → … → 5 min; two failures in a row escalate the mode.
- **Climb-back:** while on an escalated mode or a degraded transport
  (WARP/Psiphon/Tor/DNS tunnel), try the normal order again after 15 min
  (20 min Android), doubling up to 60/90 min. Back on a good transport → stop.
- Network change → drop the escalation, re-detect, and health-check immediately.
- The user's Disconnect always wins: no automatic reconnect afterwards.

## تونل DNS (آخرین راه) / DNS tunnel last resort — Windows

- `dnstt-client` [v1.20260501.0](https://www.bamsoftware.com/software/dnstt/), built in
  `release.yml` from the pinned proxy.golang.org module zip (SHA-256 checked) and
  bundled as `cores\dnstt-client.exe`. Chosen over slipstream because dnstt is
  mature and maintained (May 2026 release) while slipstream-rust is still v0.1.
- **No server defaults and no keys ship with the app.** Configure via the engine
  API `POST /v1/filtering/dns-tunnel` (or a signed feed node with
  `engine: dnstt`, params `domain`, `pubkey`):

```json
{"enabled": true, "domain": "t.example.com", "pubkey": "<64 hex>",
 "resolver_type": "udp", "resolver": ""}
```

  With `udp` and no resolver, the app tries Shecan (domestic recursive resolver,
  most likely to survive a shutdown), then `8.8.8.8:53`, then DoH `dns.google`.
- The dnstt server must forward to a SOCKS5 proxy (optional `socks_user`/`socks_pass`).
- Android: not shipped (no native binary); WARP stays the Android fallback.

## Engine API

| Desktop IPC | Android (gomobile) | |
|---|---|---|
| `GET /v1/filtering` | `FilteringStatus()` | detection, supervisor counters, cached clean IPs |
| `POST /v1/filtering/detect` | `DetectFilteringMode()` | run detection now |
| `POST /v1/filtering/scan` | `RunCleanIPScan()` | run a clean-IP scan now (disconnected only) |
| `POST /v1/filtering/dns-tunnel` | — | save dnstt settings |

## محدودیت‌ها / Limitations

- sing-box 1.14.4 has **no XHTTP transport** (`unknown transport type: xhttp`);
  XHTTP nodes run on Xray-core, i.e. Windows only. Android uses WS/gRPC/HTTPUpgrade.
- sing-box has no TLS padding option; XHTTP padding (`x_padding` →
  `xPaddingBytes`) is applied on the Xray side.
- QUIC version-negotiation probe could not be verified from the build box (its
  egress drops UDP/443 entirely); UDP verdict also uses the UDP/53 probe.
- Thresholds (probe hosts, majority rule) need tuning with real data from MCI,
  Irancell, TCI and fixed-line ISPs.
