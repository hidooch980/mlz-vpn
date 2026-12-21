#!/usr/bin/env bash
# MLZ dedicated server health check (wave 2.0.0): service state, config
# validity and listening port. Prints facts only; exit 1 when unhealthy.
#   bash scripts/server/health-check.sh
set -uo pipefail

BASE="/etc/mlz-server"
[ -f "$BASE/server.env" ] || { echo "not installed ($BASE/server.env missing)"; exit 1; }
# shellcheck disable=SC1091
. "$BASE/server.env"

fail=0
if systemctl is-active --quiet mlz-server; then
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

if ss -ltn "sport = :$PORT" | grep -q LISTEN; then
  echo "port $PORT: listening"
else
  echo "port $PORT: NOT listening"; fail=1
fi

exit "$fail"
