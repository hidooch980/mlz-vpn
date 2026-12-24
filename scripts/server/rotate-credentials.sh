#!/usr/bin/env bash
# MLZ dedicated server credential rotation (wave 2.0.0).
# Generates a fresh UUID + Reality keypair ON the server, rewrites the
# config, restarts the service and writes a new feed entry. The old
# credential stops working immediately, so publish the new feed entry
# (feedgen -dedicated-file) right after rotating.
#   bash scripts/server/rotate-credentials.sh
# Dry-run: MLZ_SERVER_DRY_RUN=1 bash scripts/server/rotate-credentials.sh
set -euo pipefail

BASE="/etc/mlz-server"
DRY_RUN="${MLZ_SERVER_DRY_RUN:-0}"

if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] would read $BASE/server.env, generate fresh UUID + Reality"
  echo "[dry-run] keypair on the server, rewrite $BASE/config.json (0600),"
  echo "[dry-run] restart mlz-server and write a new $BASE/feed-entry.txt."
  echo "[dry-run] The old credential would stop working immediately."
  exit 0
fi

[ "$(id -u)" = "0" ] || { echo "run as root on the VPS" >&2; exit 1; }
[ -f "$BASE/server.env" ] || { echo "$BASE/server.env missing; install first" >&2; exit 1; }
# server.env is sourced as root: refuse a group/world-writable copy.
case "$(stat -c '%a' "$BASE/server.env" 2>/dev/null || echo 600)" in
  ?[2367]?|??[2367]) echo "$BASE/server.env is writable by others; fix permissions first" >&2; exit 1 ;;
esac
# shellcheck disable=SC1091
. "$BASE/server.env"

# Re-running install with the recorded parameters is the rotation: it
# regenerates every credential and rewrites config + feed entry.
MLZ_CORE="$CORE" MLZ_SERVER_DOMAIN="$DOMAIN" MLZ_SERVER_REGION="$REGION" \
MLZ_SERVER_SNI="$SNI" MLZ_SERVER_PORT="$PORT" \
  bash "$(dirname "$0")/install-dedicated.sh"

systemctl restart mlz-server
echo "Rotated. Publish the new $BASE/feed-entry.txt via feedgen -dedicated-file now;"
echo "clients on the old credential can no longer connect."
