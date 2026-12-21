# Third-party components and their licenses

MLZ VPN links against and redistributes software written by other people. This
file lists what ships in a release, under which license, and where to get the
corresponding source. It is published with every release artifact.

If you find an error here, open an issue: getting attribution wrong is a bug.

## Why MLZ VPN itself is GPL-3.0

`engine/` imports `github.com/sagernet/sing-box` as a Go library. sing-box is
GPL-3.0-or-later, and linking it into `mlz-engine.exe` and into the Android
`.aar` makes those binaries a derivative work. They can therefore only be
distributed under GPL-3.0-or-later. Earlier releases carried an MIT notice,
which was incorrect.

The Flutter application in `app/` is distributed as part of the same combined
work and is covered by the same license.

## Linked libraries (compiled into our binaries)

| Component | Version | License | Source |
|---|---|---|---|
| sing-box | v1.14.10 | GPL-3.0-or-later, with an additional clause on names and implied association | https://github.com/SagerNet/sing-box |
| sigstore-go (keyless update-manifest verification) | v1.0.0 | Apache-2.0 | https://github.com/sigstore/sigstore-go |

### sing-box additional clause

The sing-box license adds, after the standard GPL-3.0 text:

> In addition, no derivative work may use the name or imply association with
> this application without prior consent.

MLZ VPN names sing-box only to state factually which core is in use, and does
not claim endorsement by, or association with, the sing-box project.

## Binaries bundled in the Windows release

These are shipped unmodified next to our executable. Each is a separate work;
bundling them does not relicense them, and the digest of each is pinned both
in `release.yml` and inside `mlz-engine.exe`, which refuses to execute a core
whose SHA-256 does not match.

| Binary | Version | License | Source |
|---|---|---|---|
| `sing-box.exe` | v1.14.10 | GPL-3.0-or-later (+ clause above) | https://github.com/SagerNet/sing-box |
| `xray.exe` | v26.11.9 | MPL-2.0 | https://github.com/XTLS/Xray-core |
| `psiphon-tunnel-core.exe` | pinned commit `ef9ab04` of psiphon-tunnel-core-binaries | GPL-3.0 | https://github.com/Psiphon-Labs/psiphon-tunnel-core |
| `tor.exe` | Tor Expert Bundle 16.0.3 | BSD-3-Clause | https://gitlab.torproject.org/tpo/core/tor |
| `lyrebird.exe` | Tor Expert Bundle 16.0.3 | BSD-2-Clause | https://gitlab.torproject.org/tpo/anti-censorship/pluggable-transports/lyrebird |
| `dnstt-client.exe` | v1.20260501.0, built from the pinned module zip | MIT | https://www.bamsoftware.com/software/dnstt/ |

## Data files

| File | Source | License |
|---|---|---|
| `rules/geosite-ir.srs`, `rules/geoip-ir.srs` | Chocolate4U/Iran-sing-box-rules, commit `2cc0db3` | See upstream repository |

## Fonts

| Font | Version | License |
|---|---|---|
| Vazirmatn | v33.003 | SIL Open Font License 1.1 (`app/assets/fonts/Vazirmatn-OFL.txt`) |

## Obtaining the corresponding source

For every GPL component above, the complete corresponding source is available
at the upstream URL listed, at the exact version or commit named. The source
of MLZ VPN itself is this repository; each release is tagged.

## Open item: Psiphon

MLZ VPN currently launches `psiphon-tunnel-core.exe` with the public sponsor
identifier `FFFFFFFFFFFFFFFF`. Whether that is acceptable for a redistributed
third-party client is a question for the Psiphon project, not something this
file can answer. Until Psiphon confirms it, treat the Psiphon fallback as
experimental.
