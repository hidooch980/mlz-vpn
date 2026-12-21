#!/usr/bin/env bash
# MLZ VPN independent mirror: one feed build cycle (wave 1.1.0, adapter-ready
# until the owner deploys it on a VPS — see docs/MIRROR-DEPLOY-FA.md).
#
# Two stages, mirroring the GitHub Actions pipeline:
#   1. test+select as the unprivileged mlz-test user (NO signing key in env)
#   2. sign as root, reading the key from /etc/mlz-mirror/feed-key.env
#      (mode 600, never in this repo), then publish atomically.
# version.json and its keyless Sigstore bundle
# (version.json.sigstore.json) are mirrored as-is from GitHub Releases;
# clients verify the bundle against the manifest from the same mirror, so
# both files must always travel together.
#
# Usage: run-feed.sh [quick|full]   (default quick)
set -euo pipefail

MODE="${1:-quick}"
BASE="${MLZ_MIRROR_BASE:-/opt/mlz-mirror}"
WWW="$BASE/www"
STATE="$BASE/state"
BIN="$BASE/bin"
KEY_ENV="${MLZ_MIRROR_KEY_ENV:-/etc/mlz-mirror/feed-key.env}"
MANIFEST_SRC="${MLZ_MANIFEST_SRC:-https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json}"

mkdir -p "$WWW" "$STATE"
exec 9>"$STATE/run-feed.lock"
flock -n 9 || { echo "another feed run is in progress" >&2; exit 0; }

COMMON=(-test -report-only -seed-feed "$WWW/feed.v1.json" -per-country 8
  -budget 10s -min-nodes 10 -allow-degraded -min-degraded 3
  -report "$STATE/report.json" -selected-out "$STATE/selected.json")
if [ "$MODE" = "full" ]; then
  COMMON+=(-default-sources -max-candidates 6000)
fi

# Stage 1: untrusted configs are tested without the key anywhere near.
sudo -u mlz-test env -i PATH=/usr/local/bin:/usr/bin:/bin HOME="$STATE" \
  SINGBOX_BIN="$BIN/sing-box" XRAY_BIN="$BIN/xray" \
  "$BIN/feedgen" "${COMMON[@]}"

# Stage 2: sign only. feedgen re-validates the selected artifact and refuses
# insecure or too-small selections; a failed run keeps the previous feed.
# shellcheck disable=SC1090
set -a; . "$KEY_ENV"; set +a
"$BIN/feedgen" -sign-selected "$STATE/selected.json" -sign-min-nodes 3 \
  -out "$WWW/feed.v1.json.tmp"
mv "$WWW/feed.v1.json.tmp" "$WWW/feed.v1.json"

# Mirror the update manifest and its Sigstore bundle unchanged (best
# effort: keep the last good pair when GitHub is unreachable). Both files
# are fetched first and only then published, bundle first, so a failed
# fetch never leaves a manifest without its matching bundle.
if curl -fsSL --max-time 30 -o "$WWW/version.json.tmp" "$MANIFEST_SRC" &&
   curl -fsSL --max-time 30 -o "$WWW/version.json.sigstore.json.tmp" "$MANIFEST_SRC.sigstore.json"; then
  mv "$WWW/version.json.sigstore.json.tmp" "$WWW/version.json.sigstore.json"
  mv "$WWW/version.json.tmp" "$WWW/version.json"
else
  rm -f "$WWW/version.json.tmp" "$WWW/version.json.sigstore.json.tmp"
  echo "manifest mirror refresh failed; keeping previous copy" >&2
fi
echo "mirror feed updated ($MODE): $(date -u +%FT%TZ)"
