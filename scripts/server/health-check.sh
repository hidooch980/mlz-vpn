#!/usr/bin/env bash
# MLZ dedicated server health check (wave 2.0.0): service state, config
# validity and listening port. Prints facts only; exit 1 when unhealthy.
#   bash scripts/server/health-check.sh
set -uo pipefail

BASE="${MLZ_SERVER_BASE:-/etc/mlz-server}"
[ -f "$BASE/server.env" ] || { echo "not installed ($BASE/server.env missing)"; exit 1; }
# shellcheck disable=SC1091
. "$BASE/server.env"

CORE="${CORE:-sing-box}"; PORT="${PORT:-443}"
fail=0
if ! command -v systemctl >/dev/null 2>&1; then
  echo "service: systemctl not available"; fail=1
elif systemctl is-active --quiet mlz-server; then
  echo "service: active"
else
  echo "service: NOT active"; fail=1
fi

if [ "$CORE" = "sing-box" ]; then
  if /usr/local/bin/sing-box check -c "$BASE/config.json" 2>/dev/null; then
    echo "config: valid (sing-box check)"
  else
    echo "config: INVALID"; fail=1
  fi
else
  if /usr/local/bin/xray run -test -c "$BASE/config.json" >/dev/null 2>&1; then
    echo "config: valid (xray -test)"
  else
    echo "config: INVALID"; fail=1
  fi
fi

if ! command -v ss >/dev/null 2>&1; then
  echo "port $PORT: ss not available, not checked"
elif ss -ltn "sport = :$PORT" | grep -q LISTEN; then
  echo "port $PORT: listening"
else
  echo "port $PORT: NOT listening"; fail=1
fi

perm="$(stat -c '%a' "$BASE/config.json" 2>/dev/null || echo '?')"
if [ "$perm" = "600" ]; then
  echo "config permissions: 600"
else
  echo "config permissions: $perm (should be 600)"; fail=1
fi
if [ -s "$BASE/feed-entry.txt" ]; then
  echo "feed entry: present (contents not shown)"
else
  echo "feed entry: MISSING"; fail=1
fi

exit "$fail"
