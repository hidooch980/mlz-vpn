#!/usr/bin/env bash
# MLZ VPN dedicated server — one-command install (wave 2.0.0, adapter-ready:
# no MLZ dedicated server exists until this runs on a real VPS the owner
# rents; see docs/DEDICATED-SERVER-FA.md).
#
# Run as root on a fresh Ubuntu 24.04 VPS:
#   MLZ_SERVER_DOMAIN=de1.example.com MLZ_SERVER_REGION=DE \
#     bash scripts/server/install-dedicated.sh
#
# What it does, all on that server only:
#   * installs the pinned sing-box (default) or Xray core, SHA-256 verified
#   * generates fresh credentials ON the server (UUID + Reality keypair);
#     nothing is generated in this repo and no credential is ever committed
#   * VLESS+Reality inbound on 443, hardened systemd unit, ufw firewall
#     (22 + 443 only), BBR, no access logs
#   * writes the client feed entry to /etc/mlz-server/feed-entry.txt (0600)
#     for the owner to move securely into feedgen's -dedicated-file input
#
# Dry-run (prints the plan, changes nothing, generates no credentials):
#   MLZ_SERVER_DRY_RUN=1 MLZ_SERVER_DOMAIN=de1.example.com \
#     bash scripts/server/install-dedicated.sh
set -euo pipefail

DOMAIN="${MLZ_SERVER_DOMAIN:?set MLZ_SERVER_DOMAIN=de1.example.com (public DNS name of this server)}"
REGION="${MLZ_SERVER_REGION:-DE}"
CORE="${MLZ_CORE:-sing-box}"           # sing-box | xray
SNI="${MLZ_SERVER_SNI:-www.microsoft.com}"
PORT="${MLZ_SERVER_PORT:-443}"
DRY_RUN="${MLZ_SERVER_DRY_RUN:-0}"
BASE="/etc/mlz-server"
BIN_DIR="/usr/local/bin"

# Pinned cores; bump together with the SHA-256 (same pins as CI/release).
SING_BOX_VERSION='1.14.10'
SING_BOX_LINUX_SHA256='735c69efe07748af75f29ab5cb6c75b233980cc8591cb8439b037e2d1d1d00ef'
XRAY_VERSION='v26.11.9'
XRAY_LINUX_SHA256='b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82'

run() {
  if [ "$DRY_RUN" = "1" ]; then echo "[dry-run] $*"; else "$@"; fi
}

case "$CORE" in sing-box|xray) ;; *) echo "MLZ_CORE must be sing-box or xray" >&2; exit 1;; esac
# Validate everything that lands in JSON, the systemd unit or ufw rules.
printf '%s' "$DOMAIN" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$' \
  || { echo "invalid MLZ_SERVER_DOMAIN: $DOMAIN" >&2; exit 1; }
printf '%s' "$SNI" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$' \
  || { echo "invalid MLZ_SERVER_SNI: $SNI" >&2; exit 1; }
printf '%s' "$REGION" | grep -Eq '^[A-Za-z0-9_-]{1,16}$' \
  || { echo "invalid MLZ_SERVER_REGION: $REGION" >&2; exit 1; }
printf '%s' "$PORT" | grep -Eq '^[0-9]{1,5}$' && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] \
  || { echo "invalid MLZ_SERVER_PORT: $PORT" >&2; exit 1; }
if [ "$DRY_RUN" != "1" ]; then
  [ "$(uname -m)" = "x86_64" ] || { echo "pinned cores are linux-amd64; this machine is $(uname -m)" >&2; exit 1; }
  for tool in curl tar sha256sum systemctl ufw; do
    command -v "$tool" >/dev/null 2>&1 || { echo "$tool is required" >&2; exit 1; }
  done
  if [ "$CORE" = "xray" ]; then
    command -v unzip >/dev/null 2>&1 || { echo "unzip is required for Xray" >&2; exit 1; }
  fi
fi
if [ "$DRY_RUN" != "1" ] && [ "$(id -u)" != "0" ]; then
  echo "run as root on the VPS" >&2; exit 1
fi

echo "MLZ dedicated server plan: core=$CORE domain=$DOMAIN region=$REGION port=$PORT sni=$SNI dry_run=$DRY_RUN"

# Service user + layout. Credentials live only under $BASE (0700).
id mlz-server >/dev/null 2>&1 || run useradd --system --home-dir "$BASE" --shell /usr/sbin/nologin mlz-server
run mkdir -p "$BASE"
run chmod 700 "$BASE"

# Pinned core, checksum-verified.
if [ "$CORE" = "sing-box" ] && [ ! -x "$BIN_DIR/sing-box" ]; then
  run curl -fsSL -o /tmp/sb.tgz "https://github.com/SagerNet/sing-box/releases/download/v${SING_BOX_VERSION}/sing-box-${SING_BOX_VERSION}-linux-amd64.tar.gz"
  if [ "$DRY_RUN" != "1" ]; then echo "${SING_BOX_LINUX_SHA256}  /tmp/sb.tgz" | sha256sum -c -; fi
  run tar -xzf /tmp/sb.tgz -C /tmp
  run install -m 0755 "/tmp/sing-box-${SING_BOX_VERSION}-linux-amd64/sing-box" "$BIN_DIR/sing-box"
fi
if [ "$CORE" = "xray" ] && [ ! -x "$BIN_DIR/xray" ]; then
  run curl -fsSL -o /tmp/xray.zip "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/Xray-linux-64.zip"
  if [ "$DRY_RUN" != "1" ]; then echo "${XRAY_LINUX_SHA256}  /tmp/xray.zip" | sha256sum -c -; fi
  run unzip -q -o /tmp/xray.zip xray -d /tmp/xray
  run install -m 0755 /tmp/xray/xray "$BIN_DIR/xray"
fi

# Credentials are generated on the server at install/rotation time only.
# In dry-run they are placeholders and nothing secret exists.
if [ "$DRY_RUN" = "1" ]; then
  UUID="00000000-0000-0000-0000-000000000000"
  PRIVATE_KEY="DRY-RUN-PLACEHOLDER"
  PUBLIC_KEY="DRY-RUN-PLACEHOLDER"
  SHORT_ID="00000000"
  echo "[dry-run] would generate UUID + Reality keypair on the server"
elif [ "$CORE" = "sing-box" ]; then
  UUID="$("$BIN_DIR/sing-box" generate uuid)"
  KEYPAIR="$("$BIN_DIR/sing-box" generate reality-keypair)"
  PRIVATE_KEY="$(echo "$KEYPAIR" | awk '/PrivateKey/{print $2}')"
  PUBLIC_KEY="$(echo "$KEYPAIR" | awk '/PublicKey/{print $2}')"
  SHORT_ID="$(head -c4 /dev/urandom | od -An -tx1 | tr -d ' \n')"
else
  UUID="$("$BIN_DIR/xray" uuid)"
  KEYPAIR="$("$BIN_DIR/xray" x25519)"
  PRIVATE_KEY="$(echo "$KEYPAIR" | awk -F': ' '/Private/{print $2}')"
  PUBLIC_KEY="$(echo "$KEYPAIR" | awk -F': ' '/Public/{print $2}')"
  SHORT_ID="$(head -c4 /dev/urandom | od -An -tx1 | tr -d ' \n')"
fi

if [ "$DRY_RUN" != "1" ] && { [ -z "$UUID" ] || [ -z "$PRIVATE_KEY" ] || [ -z "$PUBLIC_KEY" ]; }; then
  echo "credential generation failed (empty UUID or Reality key)" >&2; exit 1
fi

# Server config (0600). No access log: a dedicated MLZ server must not
# keep a record of who connected where.
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] would write $BASE/config.json (0600) for $CORE VLESS+Reality on :$PORT"
elif [ "$CORE" = "sing-box" ]; then
  umask 077
  [ -f "$BASE/config.json" ] && cp -p "$BASE/config.json" "$BASE/config.json.bak"
  cat > "$BASE/config.json" <<EOF
{
  "log": { "level": "warn", "timestamp": true },
  "inbounds": [{
    "type": "vless", "tag": "vless-in", "listen": "::", "listen_port": $PORT,
    "users": [{ "uuid": "$UUID", "flow": "xtls-rprx-vision" }],
    "tls": {
      "enabled": true, "server_name": "$SNI",
      "reality": {
        "enabled": true,
        "handshake": { "server": "$SNI", "server_port": 443 },
        "private_key": "$PRIVATE_KEY",
        "short_id": ["$SHORT_ID"]
      }
    }
  }],
  "outbounds": [{ "type": "direct", "tag": "direct" }]
}
EOF
  "$BIN_DIR/sing-box" check -c "$BASE/config.json"
else
  umask 077
  [ -f "$BASE/config.json" ] && cp -p "$BASE/config.json" "$BASE/config.json.bak"
  cat > "$BASE/config.json" <<EOF
{
  "log": { "access": "none", "error": "/dev/null", "loglevel": "warning" },
  "inbounds": [{
    "port": $PORT, "protocol": "vless",
    "settings": {
      "clients": [{ "id": "$UUID", "flow": "xtls-rprx-vision" }],
      "decryption": "none"
    },
    "streamSettings": {
      "network": "tcp", "security": "reality",
      "realitySettings": {
        "show": false, "dest": "$SNI:443", "xver": 0,
        "serverNames": ["$SNI"], "privateKey": "$PRIVATE_KEY",
        "shortIds": ["$SHORT_ID"]
      }
    }
  }],
  "outbounds": [{ "protocol": "freedom" }]
}
EOF
  "$BIN_DIR/xray" run -test -c "$BASE/config.json"
fi

# Remember install parameters (no secrets) for rotation/health scripts.
if [ "$DRY_RUN" != "1" ]; then
  printf 'CORE=%s\nDOMAIN=%s\nREGION=%s\nSNI=%s\nPORT=%s\n' \
    "$CORE" "$DOMAIN" "$REGION" "$SNI" "$PORT" > "$BASE/server.env"
  chmod 600 "$BASE/server.env" "$BASE/config.json"
  chown -R mlz-server:mlz-server "$BASE"
fi

# Hardened systemd unit.
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] would write /etc/systemd/system/mlz-server.service (hardened) and enable it"
else
  if [ "$CORE" = "sing-box" ]; then
    EXEC="$BIN_DIR/sing-box run -c $BASE/config.json"
  else
    EXEC="$BIN_DIR/xray run -c $BASE/config.json"
  fi
  cat > /etc/systemd/system/mlz-server.service <<EOF
[Unit]
Description=MLZ VPN dedicated server ($CORE)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mlz-server
ExecStart=$EXEC
Restart=on-failure
RestartSec=3
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_INET AF_INET6
LockPersonality=true
MemoryDenyWriteExecute=true
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now mlz-server
fi

# Firewall: SSH + the Reality port only. BBR for throughput.
run ufw allow 22/tcp
run ufw allow "${PORT}/tcp"
run ufw --force enable
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] would enable BBR (net.ipv4.tcp_congestion_control=bbr)"
else
  printf 'net.core.default_qdisc=fq\nnet.ipv4.tcp_congestion_control=bbr\n' \
    > /etc/sysctl.d/99-mlz-server.conf
  sysctl --system >/dev/null
fi

# Client feed entry: move this ONE line securely into feedgen's
# -dedicated-file input. It contains the live credential — never commit
# it, never paste it into chat.
FEED_URI="vless://${UUID}@${DOMAIN}:${PORT}?security=reality&sni=${SNI}&pbk=${PUBLIC_KEY}&sid=${SHORT_ID}&fp=chrome&type=tcp&flow=xtls-rprx-vision#MLZ-${REGION}-dedicated"
if [ "$DRY_RUN" = "1" ]; then
  echo "[dry-run] would write $BASE/feed-entry.txt (0600) with the client URI"
else
  umask 077
  printf '%s\n' "$FEED_URI" > "$BASE/feed-entry.txt"
  chown mlz-server:mlz-server "$BASE/feed-entry.txt"
  echo "Installed. Feed entry (contains the credential) is in $BASE/feed-entry.txt"
  echo "Next: copy it over SSH into the feedgen -dedicated-file input; see docs/DEDICATED-SERVER-FA.md"
  systemctl --no-pager --lines=0 status mlz-server || true
fi
