# Strong subscriptions: tested, per-country signed feed

The signed feed (`feeds/feed.v1.json`) is no longer a blind copy of the first
120 lines of two collectors. Every published server has passed a real
end-to-end test through sing-box or Xray-core within a hard **10-second
budget**, is labelled with the country of its **measured exit IP**, and is one
of the best few servers in that country.

## Pipeline (`engine/pkg/subtest`, wired into `feedgen -test`)

1. **Collect**: download the public GitHub subscription files listed in
   `subtest.DefaultSources` (plain or base64), parse them with the engine's own
   URI parser (vless, vmess, trojan, ss, hysteria2, tuic).
2. **Filter**: dedupe by `protocol://host:port`, drop anything with
   `insecure` / `allowInsecure` / `skip-cert-verify` (same policy as PR #2),
   and cap the pool (`-max-candidates`, default 6000) round-robin across
   transport families so a cap never removes all Reality or all UDP servers.
3. **TCP pre-check** (3 s) drops dead hosts before any core starts (skipped for
   QUIC transports).
4. **Real test**: batches of 48 servers share one temporary core; each server
   gets its own loopback SOCKS inbound. Up to 192 servers are tested at once.
   Per server, inside `probe.ServerTestBudget` (10 s) for the whole test:
   - 3 × `generate_204` over fresh tunnel connections, at least 2 must pass;
     real delay = median;
   - exit IP and country from Cloudflare `/cdn-cgi/trace` through the tunnel
     (the name in the subscription is ignored);
   - 256 KiB download from `speed.cloudflare.com` for throughput.
   A config the core rejects is bisected so one bad server cannot sink its batch.
5. **Score** = 0.40 latency + 0.25 stability + 0.15 throughput + protocol bonus
   (XHTTP+Reality 0.22, Reality 0.20, XHTTP 0.18, TLS WS/gRPC/HTTPUpgrade 0.14,
   Hysteria2 0.10, TUIC 0.08, TLS 0.06, ...), the same preference order the app
   uses in Iran (#4/#5).
6. **Select** the top `-per-country` (default 8) per exit country: first the
   best server of each transport family present (Reality, XHTTP, CDN, UDP,
   other), then fill by score; at most 2 per exit IP; Iranian exits excluded.
   Countries are ordered DE, NL, FI, FR, GB, US, TR, AE, SE, CA, SG, JP, then
   the rest by number of passing servers.
7. **Publish**: region = exit country, weight = score, tags =
   `["verified", <transport>]`, and the display name is rewritten to e.g.
   `🇩🇪 DE-01 reality` (removes Telegram channel adverts; the flag keeps
   flag-based region detection working).

## Schedule (`.github/workflows/sync-feed-and-rules.yml`)

| trigger | mode | what it does |
|---|---|---|
| every 5 min | quick | re-test only the servers already in the feed (≈10–20 s), drop dead ones, re-sign. If fewer than 10 pass it re-signs the previous servers unchanged (`-fallback-seed`) so the 5-minute-TTL feed never expires. |
| every 3 h (`17 */3 * * *`) | full | collect all sources + previous feed, test everything (≈3–5 min for 6000 candidates), keep the best per country, re-sign. |
| manual (`workflow_dispatch`) | full or quick | run it now. Run **full** once right after merging. |

Signing uses the existing `MLZ_FEED_PRIVKEY` secret exactly as before; no new
secret is needed. Cores are the pinned sing-box 1.14.4 and Xray v26.11.9,
SHA-256 verified and cached between runs. The JSON report of a full run is
uploaded as the `feed-report` artifact; a summary table lands in the job summary.

Run it locally without a key:

```sh
cd feeds
SINGBOX_BIN=/path/sing-box XRAY_BIN=/path/xray \
  go run ./cmd/feedgen -test -report-only -default-sources -seed-feed ./feed.v1.json -report /tmp/report.json
```

## In-app 10-second liveness (`engine/pkg/probe/budget.go`)

| constant | default | used for |
|---|---|---|
| `ServerTestBudget` | 10 s | per-server budget in the CI tester; per-batch budget of the in-app re-test |
| `FeedRetestConcurrency` | 32 | servers re-tested in parallel when the feed updates (also the desktop prober's parallelism) |
| `ActiveHealthInterval` | 10 s | health check of the connected server |
| `ActiveHealthIntervalThrottled` | 60 s | same, while the Android screen is off or battery saver is on |
| `ActiveHealthTimeout` | 5 s | one health check |
| `HealthFailuresBeforeFailover` | 2 | consecutive failures before auto-failover |
| `orchestrator.DeadNodeTTL` | 30 min | how long a failed server is skipped by auto-connect |

- **Feed update re-test**: whenever `SyncFeed` installs a new feed, servers the
  app has not verified yet are re-tested in parallel batches (desktop: real
  204 through a temporary sing-box; Android: TCP reachability, only while
  disconnected). Failures are marked dead and auto-connect skips them (if every
  server is dead, the full list is used rather than refusing to connect).
- **Connected health check**: every 10 s the active server is checked through
  the Clash API (`generate_204`); after 2 consecutive failures it is marked
  dead and the engine reconnects to the next best server. Android forwards
  screen on/off and battery-saver broadcasts via `Mobile.setPowerState`.
  When PR #5's mode-aware stall failover lands, `failoverFrom` should call it.

## Sources and terms

Public collectors republish configs that third parties posted on Telegram and
elsewhere. Licenses below are the collector repos' own; "none" means no
license file. The configs themselves are shared, short-lived servers run by
unknown operators: they can disappear within hours, be rate-limited, or log
traffic. The feed only republishes servers that passed a test minutes earlier,
strips the channel adverts, and the app still prefers its own in-Iran ranking.
Review the sources' terms before relying on this for anything sensitive.

See `subtest.DefaultSources` for the exact files.

### Turkey and UAE

Per-country files from Argh73/VpnConfigCollector (`Splitted-By-Country`),
SoliSpirit/v2ray-configs (`Countries/`) and Au1rxx/free-vpn-subscriptions
(`by-country`) are listed first. Measured on 2026-11-30 (exit IP geolocated
through the tunnel, 10 s budget): **no server with a Turkish exit passed**;
the 165 unique "Turkey" servers were 53% dead at TCP and the 8 that worked
exited in NL/US/JP/SG/CA/AT (the label is the entry IP or a guess from the
name). UAE exits pass only occasionally (1–3 per run, ~1.3 s from a US box).
Public TR/AE servers are few, mostly short-lived datacenter VPSes, so expect
these countries to be empty in many runs.
