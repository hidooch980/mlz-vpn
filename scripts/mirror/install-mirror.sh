#!/usr/bin/env bash
# MLZ VPN independent feed/update mirror — one-command VPS install
# (wave 1.1.0, adapter-ready: no mirror is live until this runs on a real
# server; see docs/MIRROR-DEPLOY-FA.md).
#
# Run as root on a fresh Ubuntu 24.04 VPS from a checkout of this repo:
#   MLZ_MIRROR_DOMAIN=mirror.example.com bash scripts/mirror/install-mirror.sh
#
# It automates everything automatable: users, directories, pinned test
# cores (SHA-256 verified, same pins as CI), feedgen build, cron schedule
# and a Caddy site with automatic HTTPS. The only things it cannot do for
# you: point the domain's DNS at the VPS, and place the feed private key in
# /etc/mlz-mirror/feed-key.env (a secret must never travel through a script
# argument or this repo).
set -euo pipefail

DOMAIN="${MLZ_MIRROR_DOMAIN:?set MLZ_MIRROR_DOMAIN=mirror.example.com}"
BASE="${MLZ_MIRROR_BASE:-/opt/mlz-mirror}"
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DRY_RUN="${MLZ_MIRROR_DRY_RUN:-0}"

# Same pinned cores as .github/workflows/sync-feed-and-rules.yml.
SING_BOX_VERSION='1.14.10'
SING_BOX_LINUX_SHA256='735c69efe07748af75f29ab5cb6c75b233980cc8591cb8439b037e2d1d1d00ef'
XRAY_VERSION='v26.11.9'
XRAY_LINUX_SHA256='b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82'

run() {
  if [ "$DRY_RUN" = "1" ]; then echo "[dry-run] $*"; else "$@"; fi
}

if [ "$DRY_RUN" != "1" ] && [ "$(id -u)" != "0" ]; then
  echo "run as root on the VPS" >&2; exit 1
fi

# Users and layout: the tester never sees the key; only root signs.
id mlz-test >/dev/null 2>&1 || run useradd --system --home-dir "$BASE/state" --shell /usr/sbin/nologin mlz-test
run mkdir -p "$BASE/bin" "$BASE/state" "$BASE/www" /etc/mlz-mirror
run chown -R mlz-test:mlz-test "$BASE/state"
run chmod 700 /etc/mlz-mirror

# Pinned test cores, checksum-verified.
if [ ! -x "$BASE/bin/sing-box" ]; then
  run curl -fsSL -o /tmp/sb.tgz "https://github.com/SagerNet/sing-box/releases/download/v${SING_BOX_VERSION}/sing-box-${SING_BOX_VERSION}-linux-amd64.tar.gz"
  if [ "$DRY_RUN" != "1" ]; then echo "${SING_BOX_LINUX_SHA256}  /tmp/sb.tgz" | sha256sum -c -; fi
  run tar -xzf /tmp/sb.tgz -C /tmp
  run install -m 0755 "/tmp/sing-box-${SING_BOX_VERSION}-linux-amd64/sing-box" "$BASE/bin/sing-box"
fi
if [ ! -x "$BASE/bin/xray" ]; then
  run curl -fsSL -o /tmp/xray.zip "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/Xray-linux-64.zip"
  if [ "$DRY_RUN" != "1" ]; then echo "${XRAY_LINUX_SHA256}  /tmp/xray.zip" | sha256sum -c -; fi
  run unzip -q -o /tmp/xray.zip xray -d /tmp/xray
  run install -m 0755 /tmp/xray/xray "$BASE/bin/xray"
fi

# Build feedgen from this checkout (Go 1.25+ must be installed).
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] (cd $REPO_ROOT/feeds && go build -o $BASE/bin/feedgen ./cmd/feedgen)"
else
  (cd "$REPO_ROOT/feeds" && go build -o "$BASE/bin/feedgen" ./cmd/feedgen)
fi
run install -m 0755 "$REPO_ROOT/scripts/mirror/run-feed.sh" "$BASE/run-feed.sh"

# Cron: quick re-test every 30 minutes, full collect every 3 hours — the
# same cadence as CI, but a real cron instead of GitHub's best-effort one.
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] write /etc/cron.d/mlz-mirror"
else
  cat > /etc/cron.d/mlz-mirror <<EOF
# MLZ VPN independent mirror (wave 1.1.0)
*/30 * * * * root $BASE/run-feed.sh quick >> $BASE/state/cron.log 2>&1
17 */3 * * * root $BASE/run-feed.sh full >> $BASE/state/cron.log 2>&1
EOF
  chmod 644 /etc/cron.d/mlz-mirror
fi

# HTTPS site via Caddy (automatic certificates once DNS points here).
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] write /etc/caddy/Caddyfile for $DOMAIN -> $BASE/www"
elif command -v caddy >/dev/null 2>&1; then
  cat > /etc/caddy/Caddyfile <<EOF
$DOMAIN {
	root * $BASE/www
	file_server
	header Cache-Control "public, max-age=60"
	encode gzip
}
EOF
  systemctl reload caddy || systemctl restart caddy
else
  echo "Caddy not installed; install it (https://caddyserver.com/docs/install)" >&2
  echo "then serve $BASE/www for $DOMAIN over HTTPS." >&2
fi

cat <<EOF

Mirror installed (adapter-ready until the two owner-only steps below).
Remaining, deliberately manual:
  1. DNS: point $DOMAIN at this VPS.
  2. Secret: create /etc/mlz-mirror/feed-key.env (chmod 600) containing
     MLZ_FEED_PRIVKEY=<the existing feed private key from the secret store>
  3. First run: $BASE/run-feed.sh full
  4. Client: add these to independentFeedMirrorURLs /
     independentManifestMirrorURLs in engine/cmd/mlz-engine/main.go and
     engine/mobile/api.go, then ship a release:
       https://$DOMAIN/feed.v1.json
       https://$DOMAIN/version.json
EOF
