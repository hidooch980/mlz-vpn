#!/usr/bin/env bash
# MLZ VPN personal server — one-click install on the USER'S OWN VPS.
#
# This is different from install-dedicated.sh (the future MLZ-operated
# dedicated feed server, one shared credential published in the signed
# feed). Here the server is yours: every person gets their own credential,
# nothing is published anywhere, and no credential ever enters this repo.
#
#   sudo MLZ_PERSONAL_DOMAIN=de1.example.com \
#     bash scripts/server/personal-server.sh install
#   sudo bash scripts/server/personal-server.sh add-user ali
#   sudo bash scripts/server/personal-server.sh show-user ali
#   sudo bash scripts/server/personal-server.sh rotate-user ali
#   sudo bash scripts/server/personal-server.sh remove-user ali
#   sudo bash scripts/server/personal-server.sh list-users
#   sudo bash scripts/server/personal-server.sh health
#
# install options (flags or env): --domain/MLZ_PERSONAL_DOMAIN (required),
# --core sing-box|xray (default sing-box), --port (default 443),
# --sni (default www.microsoft.com), --user NAME (first user, default me),
# --sub-domain/MLZ_PERSONAL_SUB_DOMAIN (optional HTTPS subscription links
# via Caddy on :8443; needs Caddy installed and DNS pointing at this VPS).
#
# Dry-run (prints the plan, writes nothing, generates no credential):
#   bash scripts/server/personal-server.sh --dry-run install --domain de1.example.com
#   MLZ_SERVER_DRY_RUN=1 bash scripts/server/personal-server.sh add-user ali
#
# Test overrides (used by the dry-run/sandbox tests, not needed in
# production): MLZ_PERSONAL_BASE, MLZ_PERSONAL_BIN_DIR, MLZ_PERSONAL_WWW,
# MLZ_PERSONAL_SYSTEMD_DIR, MLZ_PERSONAL_SKIP_SERVICE=1,
# MLZ_PERSONAL_SKIP_FIREWALL=1.
set -euo pipefail

BASE="${MLZ_PERSONAL_BASE:-/etc/mlz-personal}"
BIN_DIR="${MLZ_PERSONAL_BIN_DIR:-/usr/local/bin}"
WWW="${MLZ_PERSONAL_WWW:-/var/www/mlz-personal}"
SYSTEMD_DIR="${MLZ_PERSONAL_SYSTEMD_DIR:-/etc/systemd/system}"
SKIP_SERVICE="${MLZ_PERSONAL_SKIP_SERVICE:-0}"
SKIP_FIREWALL="${MLZ_PERSONAL_SKIP_FIREWALL:-0}"
DRY_RUN="${MLZ_SERVER_DRY_RUN:-0}"
SERVICE="mlz-personal"

# Same pinned cores as install-dedicated.sh / CI; bump together with SHA-256.
SING_BOX_VERSION='1.14.10'
SING_BOX_LINUX_SHA256='735c69efe07748af75f29ab5cb6c75b233980cc8591cb8439b037e2d1d1d00ef'
XRAY_VERSION='v26.11.9'
XRAY_LINUX_SHA256='b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82'

die() { echo "error: $*" >&2; exit 1; }
usage() {
  sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'
}

# ---- argument parsing: --dry-run may appear anywhere -------------------
ARGS=()
for a in "$@"; do
  if [ "$a" = "--dry-run" ]; then DRY_RUN=1; else ARGS+=("$a"); fi
done
CMD="${ARGS[0]:-help}"
REST=("${ARGS[@]:1}")

valid_name()   { printf '%s' "$1" | grep -Eq '^[A-Za-z0-9_-]{1,32}$'; }
valid_domain() { printf '%s' "$1" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$'; }
valid_port()   { printf '%s' "$1" | grep -Eq '^[0-9]{1,5}$' && [ "$1" -ge 1 ] && [ "$1" -le 65535 ]; }

require_root_unless_test() {
  if [ "$DRY_RUN" = "1" ]; then return 0; fi
  if [ -n "${MLZ_PERSONAL_BASE:-}" ] && [ "$SKIP_SERVICE" = "1" ]; then return 0; fi
  [ "$(id -u)" = "0" ] || die "run as root (sudo) on your VPS"
}

# ---- state: server.env (0600, parsed, never sourced) + users.tsv -------
# users.tsv lines: name<TAB>uuid<TAB>subscription-token   (file is 0600)
CORE="" DOMAIN="" SNI="" PORT="" PUBLIC_KEY="" PRIVATE_KEY="" SHORT_ID="" SUB_DOMAIN=""
load_env() {
  [ -f "$BASE/server.env" ] || die "not installed ($BASE/server.env missing); run install first"
  local key value
  while IFS='=' read -r key value; do
    case "$key" in
      CORE) CORE="$value" ;; DOMAIN) DOMAIN="$value" ;; SNI) SNI="$value" ;;
      PORT) PORT="$value" ;; PUBLIC_KEY) PUBLIC_KEY="$value" ;;
      PRIVATE_KEY) PRIVATE_KEY="$value" ;; SHORT_ID) SHORT_ID="$value" ;;
      SUB_DOMAIN) SUB_DOMAIN="$value" ;;
    esac
  done < "$BASE/server.env"
  [ -n "$CORE" ] && [ -n "$DOMAIN" ] && [ -n "$PRIVATE_KEY" ] \
    || die "$BASE/server.env is incomplete; reinstall"
}
save_env() {
  umask 077
  printf 'CORE=%s\nDOMAIN=%s\nSNI=%s\nPORT=%s\nPUBLIC_KEY=%s\nPRIVATE_KEY=%s\nSHORT_ID=%s\nSUB_DOMAIN=%s\n' \
    "$CORE" "$DOMAIN" "$SNI" "$PORT" "$PUBLIC_KEY" "$PRIVATE_KEY" "$SHORT_ID" "$SUB_DOMAIN" \
    > "$BASE/server.env.tmp"
  chmod 600 "$BASE/server.env.tmp"
  mv "$BASE/server.env.tmp" "$BASE/server.env"
}
touch_users() { umask 077; [ -f "$BASE/users.tsv" ] || : > "$BASE/users.tsv"; chmod 600 "$BASE/users.tsv"; }
user_field() { # name field-index(2=uuid 3=token)
  awk -F'\t' -v n="$1" -v f="$2" '$1==n{print $f; found=1} END{exit !found}' "$BASE/users.tsv"
}
user_exists() { awk -F'\t' -v n="$1" '$1==n{found=1} END{exit !found}' "$BASE/users.tsv"; }

gen_uuid() {
  if [ "$CORE" = "sing-box" ]; then "$BIN_DIR/sing-box" generate uuid
  else "$BIN_DIR/xray" uuid; fi
}
gen_token() { head -c16 /dev/urandom | od -An -tx1 | tr -d ' \n'; }

user_uri() { # name uuid
  printf 'vless://%s@%s:%s?security=reality&sni=%s&pbk=%s&sid=%s&fp=chrome&type=tcp&flow=xtls-rprx-vision#MLZ-personal-%s' \
    "$2" "$DOMAIN" "$PORT" "$SNI" "$PUBLIC_KEY" "$SHORT_ID" "$1"
}

# Subscription payload = base64 of the user's vless link (the format MLZ
# VPN and common clients import as a subscription). With --sub-domain the
# payload is also served over HTTPS at https://<sub>:8443/sub/<token>;
# the token is a 128-bit secret and rotating the user kills the old link.
write_sub_file() { # name uuid token
  [ -n "$SUB_DOMAIN" ] || return 0
  mkdir -p "$WWW/sub"
  chmod 755 "$WWW" "$WWW/sub"
  user_uri "$1" "$2" | base64 | tr -d '\n' > "$WWW/sub/$3"
  printf '\n' >> "$WWW/sub/$3"
  chmod 644 "$WWW/sub/$3"
}
remove_sub_file() { [ -n "${1:-}" ] && rm -f "$WWW/sub/$1"; return 0; }

print_user() { # name
  local uuid token uri
  uuid="$(user_field "$1" 2)" || die "no such user: $1"
  token="$(user_field "$1" 3)"
  uri="$(user_uri "$1" "$uuid")"
  echo "User: $1"
  echo "Link (add as personal server / subscription in MLZ VPN):"
  echo "  $uri"
  if [ -n "$SUB_DOMAIN" ]; then
    echo "Subscription link (HTTPS, keep secret — anyone with it can connect):"
    echo "  https://${SUB_DOMAIN}:8443/sub/${token}"
  else
    echo "Subscription payload (base64, import as subscription content):"
    printf '  %s\n' "$(printf '%s' "$uri" | base64 | tr -d '\n')"
    echo "  (no HTTPS subscription link: reinstall with --sub-domain + Caddy for one)"
  fi
  if command -v qrencode >/dev/null 2>&1; then
    echo "QR (scan with the phone camera / MLZ VPN):"
    qrencode -t ANSIUTF8 "$uri"
  else
    echo "QR: install qrencode (apt-get install -y qrencode) and re-run show-user $1"
  fi
  echo "Warning: this link IS the credential. Send it only to $1, over a private channel."
}

# ---- config generation from users.tsv -----------------------------------
write_config() {
  local users_json="" name uuid token first=1
  while IFS="$(printf '\t')" read -r name uuid token; do
    [ -n "$name" ] || continue
    [ "$first" = "1" ] || users_json="${users_json},"
    first=0
    if [ "$CORE" = "sing-box" ]; then
      users_json="${users_json}{\"name\":\"$name\",\"uuid\":\"$uuid\",\"flow\":\"xtls-rprx-vision\"}"
    else
      users_json="${users_json}{\"id\":\"$uuid\",\"flow\":\"xtls-rprx-vision\",\"email\":\"$name@mlz-personal\"}"
    fi
  done < "$BASE/users.tsv"

  umask 077
  if [ "$CORE" = "sing-box" ]; then
    cat > "$BASE/config.json.tmp" <<EOF
{
  "log": { "level": "warn", "timestamp": true },
  "inbounds": [{
    "type": "vless", "tag": "vless-in", "listen": "::", "listen_port": $PORT,
    "users": [$users_json],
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
  else
    cat > "$BASE/config.json.tmp" <<EOF
{
  "log": { "access": "none", "error": "/dev/null", "loglevel": "warning" },
  "inbounds": [{
    "port": $PORT, "protocol": "vless",
    "settings": { "clients": [$users_json], "decryption": "none" },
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
  fi
  chmod 600 "$BASE/config.json.tmp"
  # Validate before replacing the live config; keep the old one on failure.
  if [ -x "$BIN_DIR/$CORE" ]; then
    local ok=1
    if [ "$CORE" = "sing-box" ]; then
      "$BIN_DIR/sing-box" check -c "$BASE/config.json.tmp" >/dev/null 2>&1 || ok=0
    else
      "$BIN_DIR/xray" run -test -c "$BASE/config.json.tmp" >/dev/null 2>&1 || ok=0
    fi
    if [ "$ok" != "1" ]; then
      rm -f "$BASE/config.json.tmp"
      die "generated config failed $CORE validation; previous config kept"
    fi
  fi
  [ -f "$BASE/config.json" ] && cp -p "$BASE/config.json" "$BASE/config.json.bak"
  mv "$BASE/config.json.tmp" "$BASE/config.json"
}

restart_service() {
  if [ "$SKIP_SERVICE" = "1" ]; then echo "[skip-service] would restart $SERVICE"; return 0; fi
  systemctl restart "$SERVICE"
}

# ---- core download (pinned + SHA-256, same pins as dedicated) ----------
ensure_core() {
  [ -x "$BIN_DIR/$CORE" ] && return 0
  [ "$(uname -m)" = "x86_64" ] || die "pinned cores are linux-amd64; this machine is $(uname -m)"
  command -v curl >/dev/null 2>&1 || die "curl is required"
  local tmp; tmp="$(mktemp -d)"
  if [ "$CORE" = "sing-box" ]; then
    curl -fsSL -o "$tmp/sb.tgz" "https://github.com/SagerNet/sing-box/releases/download/v${SING_BOX_VERSION}/sing-box-${SING_BOX_VERSION}-linux-amd64.tar.gz"
    echo "${SING_BOX_LINUX_SHA256}  $tmp/sb.tgz" | sha256sum -c -
    tar -xzf "$tmp/sb.tgz" -C "$tmp"
    install -m 0755 "$tmp/sing-box-${SING_BOX_VERSION}-linux-amd64/sing-box" "$BIN_DIR/sing-box"
  else
    command -v unzip >/dev/null 2>&1 || die "unzip is required for Xray (apt-get install -y unzip)"
    curl -fsSL -o "$tmp/xray.zip" "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/Xray-linux-64.zip"
    echo "${XRAY_LINUX_SHA256}  $tmp/xray.zip" | sha256sum -c -
    unzip -q -o "$tmp/xray.zip" xray -d "$tmp/xray"
    install -m 0755 "$tmp/xray/xray" "$BIN_DIR/xray"
  fi
  rm -rf "$tmp"
}

gen_keypair() {
  local out
  if [ "$CORE" = "sing-box" ]; then
    out="$("$BIN_DIR/sing-box" generate reality-keypair)"
    PRIVATE_KEY="$(printf '%s\n' "$out" | awk '/PrivateKey/{print $2}')"
    PUBLIC_KEY="$(printf '%s\n' "$out" | awk '/PublicKey/{print $2}')"
  else
    out="$("$BIN_DIR/xray" x25519)"
    PRIVATE_KEY="$(printf '%s\n' "$out" | awk -F': ' '/Private/{print $2}')"
    PUBLIC_KEY="$(printf '%s\n' "$out" | awk -F': ' '/Public/{print $2}')"
  fi
  SHORT_ID="$(head -c4 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  [ -n "$PRIVATE_KEY" ] && [ -n "$PUBLIC_KEY" ] || die "Reality keypair generation failed"
}

# ---- commands ------------------------------------------------------------
cmd_install() {
  DOMAIN="${MLZ_PERSONAL_DOMAIN:-}"; CORE="${MLZ_CORE:-sing-box}"
  PORT="${MLZ_PERSONAL_PORT:-443}"; SNI="${MLZ_PERSONAL_SNI:-www.microsoft.com}"
  SUB_DOMAIN="${MLZ_PERSONAL_SUB_DOMAIN:-}"
  local first_user="me"
  while [ "${#REST[@]}" -gt 0 ]; do
    case "${REST[0]}" in
      --domain) DOMAIN="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      --core) CORE="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      --port) PORT="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      --sni) SNI="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      --user) first_user="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      --sub-domain) SUB_DOMAIN="${REST[1]:-}"; REST=("${REST[@]:2}") ;;
      *) die "unknown install option: ${REST[0]}" ;;
    esac
  done
  [ -n "$DOMAIN" ] || die "set --domain de1.example.com (public DNS name of this VPS)"
  valid_domain "$DOMAIN" || die "invalid domain: $DOMAIN"
  valid_domain "$SNI" || die "invalid SNI: $SNI"
  [ -z "$SUB_DOMAIN" ] || valid_domain "$SUB_DOMAIN" || die "invalid sub-domain: $SUB_DOMAIN"
  valid_port "$PORT" || die "invalid port: $PORT"
  valid_name "$first_user" || die "invalid user name: $first_user"
  case "$CORE" in sing-box|xray) ;; *) die "--core must be sing-box or xray" ;; esac

  if [ "$DRY_RUN" = "1" ]; then
    echo "[dry-run] install personal server: core=$CORE domain=$DOMAIN port=$PORT sni=$SNI first_user=$first_user sub_domain=${SUB_DOMAIN:-none}"
    echo "[dry-run] would: download pinned $CORE (SHA-256 verified) if missing,"
    echo "[dry-run] generate Reality keypair ON this server, write $BASE/{server.env,users.tsv,config.json} (0600),"
    echo "[dry-run] write hardened systemd unit $SERVICE, open firewall 22+$PORT/tcp${SUB_DOMAIN:+ +80+8443/tcp for subscription HTTPS},"
    echo "[dry-run] create user '$first_user' and print its link + QR. Nothing written, no credential generated."
    return 0
  fi
  require_root_unless_test
  [ ! -f "$BASE/server.env" ] || die "already installed ($BASE/server.env exists); add-user / rotate-user instead, or uninstall first"

  mkdir -p "$BASE" "$BIN_DIR"
  chmod 700 "$BASE"
  if [ "$SKIP_SERVICE" != "1" ] && ! id mlz-personal >/dev/null 2>&1; then
    useradd --system --home-dir "$BASE" --shell /usr/sbin/nologin mlz-personal
  fi
  ensure_core
  gen_keypair
  save_env
  touch_users
  local uuid token
  uuid="$(gen_uuid)"; token="$(gen_token)"
  printf '%s\t%s\t%s\n' "$first_user" "$uuid" "$token" >> "$BASE/users.tsv"
  write_config
  write_sub_file "$first_user" "$uuid" "$token"
  [ "$SKIP_SERVICE" = "1" ] || chown -R mlz-personal:mlz-personal "$BASE" 2>/dev/null || true

  # Hardened systemd unit (same posture as the dedicated server).
  mkdir -p "$SYSTEMD_DIR"
  cat > "$SYSTEMD_DIR/$SERVICE.service" <<EOF
[Unit]
Description=MLZ VPN personal server ($CORE)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mlz-personal
ExecStart=$BIN_DIR/$CORE run -c $BASE/config.json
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
  if [ "$SKIP_SERVICE" != "1" ]; then
    systemctl daemon-reload
    systemctl enable --now "$SERVICE"
  else
    echo "[skip-service] unit written to $SYSTEMD_DIR/$SERVICE.service (not enabled)"
  fi

  # Optional HTTPS subscription site via Caddy (append-only, with backup).
  if [ -n "$SUB_DOMAIN" ]; then
    if [ "$SKIP_SERVICE" = "1" ]; then
      echo "[skip-service] would configure Caddy site ${SUB_DOMAIN}:8443 -> $WWW"
    elif command -v caddy >/dev/null 2>&1; then
      local caddyfile="/etc/caddy/Caddyfile"
      mkdir -p /etc/caddy
      [ -f "$caddyfile" ] && cp -p "$caddyfile" "$caddyfile.bak-mlz-personal"
      if ! grep -q "^${SUB_DOMAIN}:8443" "$caddyfile" 2>/dev/null; then
        cat >> "$caddyfile" <<EOF

${SUB_DOMAIN}:8443 {
	root * $WWW
	header Cache-Control "no-store"
	file_server
}
EOF
      fi
      systemctl reload caddy 2>/dev/null || systemctl restart caddy
      echo "Subscription HTTPS: https://${SUB_DOMAIN}:8443/sub/<token> (DNS for $SUB_DOMAIN must point here; port 80 must be reachable for the certificate)"
    else
      echo "warning: --sub-domain set but Caddy is not installed; subscription files are in $WWW/sub/ but nothing serves them yet." >&2
      echo "Install Caddy (https://caddyserver.com/docs/install) and re-run, or serve $WWW over HTTPS yourself." >&2
    fi
  fi

  if [ "$SKIP_FIREWALL" != "1" ]; then
    if command -v ufw >/dev/null 2>&1; then
      ufw allow 22/tcp >/dev/null
      ufw allow "${PORT}/tcp" >/dev/null
      if [ -n "$SUB_DOMAIN" ]; then ufw allow 80/tcp >/dev/null; ufw allow 8443/tcp >/dev/null; fi
      ufw --force enable >/dev/null
    else
      echo "warning: ufw not found; open 22 and $PORT/tcp in your firewall yourself" >&2
    fi
    # BBR for throughput (best effort).
    if [ -w /etc/sysctl.d ]; then
      printf 'net.core.default_qdisc=fq\nnet.ipv4.tcp_congestion_control=bbr\n' > /etc/sysctl.d/99-mlz-personal.conf
      sysctl --system >/dev/null 2>&1 || true
    fi
  fi

  # QR in the terminal needs qrencode; best-effort install.
  if ! command -v qrencode >/dev/null 2>&1 && [ "$SKIP_SERVICE" != "1" ] \
     && command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get install -y -q qrencode >/dev/null 2>&1 || true
  fi

  echo "Personal server installed: $CORE VLESS+Reality on $DOMAIN:$PORT (no access log)."
  print_user "$first_user"
  echo "Add more people:  $0 add-user <name>   |   health: $0 health"
}

cmd_add_user() {
  local name="${REST[0]:-}"
  [ -n "$name" ] || die "usage: add-user <name>"
  valid_name "$name" || die "invalid user name (letters, digits, _ and -, max 32): $name"
  if [ "$DRY_RUN" = "1" ]; then
    echo "[dry-run] would generate a fresh UUID + subscription token for '$name' on this server,"
    echo "[dry-run] append it to $BASE/users.tsv (0600), regenerate config, restart $SERVICE,"
    echo "[dry-run] and print the link + QR. Nothing written, no credential generated."
    return 0
  fi
  require_root_unless_test
  load_env; touch_users
  if user_exists "$name"; then die "user already exists: $name (rotate-user to replace its credential)"; fi
  local uuid token
  uuid="$(gen_uuid)"; token="$(gen_token)"
  printf '%s\t%s\t%s\n' "$name" "$uuid" "$token" >> "$BASE/users.tsv"
  write_config
  write_sub_file "$name" "$uuid" "$token"
  restart_service
  print_user "$name"
}

cmd_remove_user() {
  local name="${REST[0]:-}"
  [ -n "$name" ] || die "usage: remove-user <name>"
  valid_name "$name" || die "invalid user name: $name"
  if [ "$DRY_RUN" = "1" ]; then
    echo "[dry-run] would delete '$name' from $BASE/users.tsv, delete its subscription file,"
    echo "[dry-run] regenerate config and restart $SERVICE. Its link stops working immediately."
    return 0
  fi
  require_root_unless_test
  load_env; touch_users
  user_exists "$name" || die "no such user: $name"
  local token; token="$(user_field "$name" 3)"
  awk -F'\t' -v n="$name" '$1!=n' "$BASE/users.tsv" > "$BASE/users.tsv.tmp"
  chmod 600 "$BASE/users.tsv.tmp"; mv "$BASE/users.tsv.tmp" "$BASE/users.tsv"
  remove_sub_file "$token"
  write_config
  restart_service
  echo "Removed user '$name'. Its link and subscription no longer work."
  if [ ! -s "$BASE/users.tsv" ]; then
    echo "warning: no users left; the server accepts nobody until add-user." >&2
  fi
}

cmd_rotate_user() {
  local name="${REST[0]:-}"
  [ -n "$name" ] || die "usage: rotate-user <name>"
  valid_name "$name" || die "invalid user name: $name"
  if [ "$DRY_RUN" = "1" ]; then
    echo "[dry-run] would generate a fresh UUID + subscription token for '$name', delete the old"
    echo "[dry-run] subscription file, regenerate config and restart $SERVICE."
    echo "[dry-run] The old link would stop working immediately."
    return 0
  fi
  require_root_unless_test
  load_env; touch_users
  user_exists "$name" || die "no such user: $name"
  local old_token uuid token
  old_token="$(user_field "$name" 3)"
  uuid="$(gen_uuid)"; token="$(gen_token)"
  awk -F'\t' -v n="$name" -v u="$uuid" -v t="$token" \
    'BEGIN{OFS="\t"} $1==n{$2=u; $3=t} {print}' "$BASE/users.tsv" > "$BASE/users.tsv.tmp"
  chmod 600 "$BASE/users.tsv.tmp"; mv "$BASE/users.tsv.tmp" "$BASE/users.tsv"
  remove_sub_file "$old_token"
  write_config
  write_sub_file "$name" "$uuid" "$token"
  restart_service
  echo "Rotated '$name'. The old link is dead; give them the new one:"
  print_user "$name"
}

cmd_list_users() {
  if [ "$DRY_RUN" = "1" ]; then echo "[dry-run] would list user names from $BASE/users.tsv (no credentials)"; return 0; fi
  require_root_unless_test
  load_env; touch_users
  echo "Users on $DOMAIN:$PORT ($CORE):"
  awk -F'\t' 'NF{print "  " $1}' "$BASE/users.tsv"
}

cmd_show_user() {
  local name="${REST[0]:-}"
  [ -n "$name" ] || die "usage: show-user <name>"
  valid_name "$name" || die "invalid user name: $name"
  if [ "$DRY_RUN" = "1" ]; then echo "[dry-run] would print link, subscription and QR for '$name' (credential not shown in dry-run)"; return 0; fi
  require_root_unless_test
  load_env; touch_users
  print_user "$name"
}

cmd_health() {
  if [ "$DRY_RUN" = "1" ]; then echo "[dry-run] would check service state, config validity, listening port and user count"; return 0; fi
  load_env
  local fail=0
  if [ "$SKIP_SERVICE" = "1" ]; then
    echo "service: skipped (MLZ_PERSONAL_SKIP_SERVICE=1)"
  elif systemctl is-active --quiet "$SERVICE"; then
    echo "service: active"
  else
    echo "service: NOT active"; fail=1
  fi
  if [ -x "$BIN_DIR/$CORE" ]; then
    local ok=1
    if [ "$CORE" = "sing-box" ]; then
      "$BIN_DIR/sing-box" check -c "$BASE/config.json" >/dev/null 2>&1 || ok=0
    else
      "$BIN_DIR/xray" run -test -c "$BASE/config.json" >/dev/null 2>&1 || ok=0
    fi
    if [ "$ok" = "1" ]; then echo "config: valid ($CORE check)"; else echo "config: INVALID"; fail=1; fi
  else
    echo "config: core binary missing ($BIN_DIR/$CORE)"; fail=1
  fi
  if command -v ss >/dev/null 2>&1; then
    if ss -ltn "sport = :$PORT" | grep -q LISTEN; then
      echo "port $PORT: listening"
    else
      echo "port $PORT: NOT listening"; [ "$SKIP_SERVICE" = "1" ] || fail=1
    fi
  else
    echo "port $PORT: ss not available, not checked"
  fi
  touch_users
  echo "users: $(awk 'NF{c++} END{print c+0}' "$BASE/users.tsv")"
  local perm
  perm="$(stat -c '%a' "$BASE/users.tsv" 2>/dev/null || echo '?')"
  if [ "$perm" = "600" ]; then echo "users.tsv permissions: 600"; else echo "users.tsv permissions: $perm (should be 600)"; fail=1; fi
  return "$fail"
}

cmd_uninstall() {
  if [ "$DRY_RUN" = "1" ]; then
    echo "[dry-run] would stop/disable $SERVICE, remove its unit, $BASE and $WWW/sub."
    echo "[dry-run] The core binary in $BIN_DIR and firewall rules would stay."
    return 0
  fi
  require_root_unless_test
  [ "${REST[0]:-}" = "--yes" ] || die "uninstall deletes every credential; re-run: uninstall --yes"
  if [ "$SKIP_SERVICE" != "1" ]; then
    systemctl disable --now "$SERVICE" 2>/dev/null || true
    systemctl daemon-reload || true
  fi
  rm -f "$SYSTEMD_DIR/$SERVICE.service"
  rm -rf "$BASE" "$WWW/sub"
  echo "Uninstalled. Core binary and firewall rules were left in place."
}

case "$CMD" in
  install) cmd_install ;;
  add-user) cmd_add_user ;;
  remove-user) cmd_remove_user ;;
  rotate-user) cmd_rotate_user ;;
  list-users) cmd_list_users ;;
  show-user) cmd_show_user ;;
  health) cmd_health ;;
  uninstall) cmd_uninstall ;;
  help|-h|--help) usage ;;
  *) echo "unknown command: $CMD" >&2; usage >&2; exit 1 ;;
esac
