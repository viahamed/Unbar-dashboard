#!/usr/bin/env bash
# Unbar Dashboard installer — online (latest release) or offline (extracted package).
# Online:  curl -fsSL https://raw.githubusercontent.com/viahamed/Unbar-dashboard/main/packaging/install.sh | sudo bash
# Offline: extract the release tar.gz, then run: sudo ./install.sh
# Unattended: UNBAR_VERSION=v1.0.1 UNBAR_DASHBOARD_PORT=2087 UNBAR_SOCKS_PORT=1080
#             UNBAR_DOMAIN=panel.example.com UNBAR_DASHBOARD_PASSWORD=... sudo -E bash install.sh
set -euo pipefail
REPO="viahamed/Unbar-dashboard"
BIN="/usr/local/bin/unbar-dashboard"
CFG_DIR="/etc/unbar-dashboard"
DATA_DIR="/var/lib/unbar-dashboard"
SERVICE="/etc/systemd/system/unbar-dashboard.service"
APP_USER="unbar-dashboard"
OLD_CFG_DIR="/etc/unbar-linux"
OLD_DATA_DIR="/var/lib/unbar-linux"

die() { echo "Error: $*" >&2; exit 1; }
[[ $(id -u) -eq 0 ]] || die "run with sudo/root"
command -v systemctl >/dev/null || die "systemd is required"
arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported architecture: $arch (supported: x86_64, ARM64)" ;;
esac
script_dir=$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" 2>/dev/null && pwd || echo .)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT

# 1) Binary: offline package first, otherwise download the latest release.
binary=""
for candidate in "$script_dir/unbar-dashboard" "$script_dir/../unbar-dashboard"; do
  [[ -x "$candidate" ]] && { binary="$candidate"; break; }
done
if [[ -z "$binary" ]]; then
  for tool in curl tar sha256sum; do command -v "$tool" >/dev/null || die "$tool is required for online install"; done
  asset="unbar-dashboard-linux-${arch}.tar.gz"
  if [[ -n "${UNBAR_VERSION:-}" ]]; then
    base="https://github.com/$REPO/releases/download/$UNBAR_VERSION"
    echo "Downloading Unbar Dashboard $UNBAR_VERSION ($arch) ..."
  else
    base="https://github.com/$REPO/releases/latest/download"
    echo "Downloading latest Unbar Dashboard ($arch) ..."
  fi
  curl -fsSL "$base/$asset" -o "$tmp/$asset" || die "download failed: $base/$asset"
  curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS" || die "download failed: $base/SHA256SUMS"
  (cd "$tmp" && grep " $asset\$" SHA256SUMS | sha256sum -c - >/dev/null) || die "SHA-256 verification failed"
  echo "SHA-256 verified."
  tar -xzf "$tmp/$asset" -C "$tmp"
  binary=$(find "$tmp" -type f -name unbar-dashboard | head -1)
fi
[[ -n "$binary" && -x "$binary" ]] || die "unbar-dashboard binary not found"
echo "Installing $("$binary" version 2>/dev/null || echo unbar-dashboard) ..."

# 2) Migrate a previous unbar-linux install, if present.
migrated=0
if [[ ! -f "$CFG_DIR/config.json" && -f "$OLD_CFG_DIR/config.json" ]]; then
  echo "Migrating existing unbar-linux configuration ..."
  systemctl disable --now unbar-linux 2>/dev/null || true
  install -d -m 700 "$CFG_DIR" "$DATA_DIR"
  cp -a "$OLD_CFG_DIR/." "$CFG_DIR/"
  cp -a "$OLD_DATA_DIR/." "$DATA_DIR/" 2>/dev/null || true
  rm -f /etc/systemd/system/unbar-linux.service /usr/local/bin/unbar-linux
  migrated=1
fi

# 3) Fresh install collects settings; an upgrade keeps the config untouched.
fresh=0
if [[ ! -f "$CFG_DIR/config.json" ]]; then
  fresh=1
  dash_port="${UNBAR_DASHBOARD_PORT:-}"; socks_port="${UNBAR_SOCKS_PORT:-}"
  domain="${UNBAR_DOMAIN:-}"; password="${UNBAR_DASHBOARD_PASSWORD:-}"
  if [[ -t 0 ]]; then
    [[ -n "$dash_port" ]] || { read -r -p "Dashboard port [2087]: " dash_port; dash_port=${dash_port:-2087}; }
    [[ -n "$socks_port" ]] || { read -r -p "Local SOCKS5 port [1080]: " socks_port; socks_port=${socks_port:-1080}; }
    [[ -n "${UNBAR_DOMAIN+x}" ]] || read -r -p "Domain for HTTPS (empty = IP + HTTP): " domain
    while [[ -z "$password" ]]; do
      read -r -s -p "Dashboard password (at least 8 characters): " password; echo
      read -r -s -p "Repeat password: " password2; echo
      [[ "$password" == "$password2" && ${#password} -ge 8 ]] || { echo "Passwords do not match or are too short."; password=""; }
    done
  fi
  dash_port=${dash_port:-2087}; socks_port=${socks_port:-1080}
  [[ "$dash_port" =~ ^[0-9]+$ ]] && ((dash_port >= 1 && dash_port <= 65535)) || die "invalid dashboard port: $dash_port"
  [[ "$socks_port" =~ ^[0-9]+$ ]] && ((socks_port >= 1 && socks_port <= 65535)) || die "invalid SOCKS5 port: $socks_port"
  [[ "$dash_port" != "$socks_port" ]] || die "dashboard and SOCKS5 ports must differ"
  [[ ${#password} -ge 8 ]] || die "dashboard password must be at least 8 characters (set UNBAR_DASHBOARD_PASSWORD)"
  [[ -z "$domain" || "$domain" =~ ^[A-Za-z0-9.-]+\.[A-Za-z]{2,}$ ]] || die "invalid domain: $domain"
fi

# 4) User, directories and binary (rollback copy kept during upgrade).
id "$APP_USER" >/dev/null 2>&1 || useradd --system --home "$DATA_DIR" --shell /usr/sbin/nologin "$APP_USER"
install -d -m 700 -o "$APP_USER" -g "$APP_USER" "$CFG_DIR" "$DATA_DIR"
backup=""; [[ -x "$BIN" ]] && { backup="$tmp/previous"; cp -a "$BIN" "$backup"; }
install -m 755 "$binary" "$BIN"
if [[ $fresh -eq 1 ]]; then
  printf '%s' "$password" | "$BIN" init --config "$CFG_DIR/config.json" \
    --dashboard-port "$dash_port" --socks-port "$socks_port" --domain "$domain"
  unset password password2
fi
chown -R "$APP_USER:$APP_USER" "$CFG_DIR" "$DATA_DIR"
chmod 600 "$CFG_DIR/config.json"

# 5) Hardened systemd service, enabled at boot.
cat >"$SERVICE" <<EOF
[Unit]
Description=Unbar Dashboard — local SOCKS5 client
After=network-online.target
Wants=network-online.target
[Service]
Type=simple
User=$APP_USER
Group=$APP_USER
ExecStart=$BIN --config $CFG_DIR/config.json --data $DATA_DIR
Restart=always
RestartSec=3
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
ReadWritePaths=$CFG_DIR $DATA_DIR
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable unbar-dashboard >/dev/null
systemctl restart unbar-dashboard

# 6) Health check, with rollback on failure.
dash_port=$(sed -n 's/.*"dashboardPort": *\([0-9]*\).*/\1/p' "$CFG_DIR/config.json" | head -1); dash_port=${dash_port:-2087}
socks_port=$(sed -n 's/.*"socksPort": *\([0-9]*\).*/\1/p' "$CFG_DIR/config.json" | head -1); socks_port=${socks_port:-1080}
domain=$(sed -n 's/.*"domain": *"\([^"]*\)".*/\1/p' "$CFG_DIR/config.json" | head -1)
healthy=0
for _ in $(seq 1 30); do
  if (exec 3<>"/dev/tcp/127.0.0.1/$dash_port") 2>/dev/null; then healthy=1; break; fi
  sleep 1
done
if [[ $healthy -ne 1 ]]; then
  journalctl -u unbar-dashboard -n 30 --no-pager >&2 || true
  if [[ -n "$backup" ]]; then
    echo "Rolling back to the previous binary ..." >&2
    install -m 755 "$backup" "$BIN"; systemctl restart unbar-dashboard || true
  fi
  die "dashboard did not start (health check failed)"
fi

# 7) Firewall: dashboard port only; SOCKS stays on loopback.
if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "Status: active"; then ufw allow "$dash_port/tcp" >/dev/null || true; fi
if command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
  firewall-cmd --permanent --add-port="$dash_port/tcp" >/dev/null || true
  firewall-cmd --reload >/dev/null || true
fi

ip=$(hostname -I 2>/dev/null | awk '{print $1}')
echo
echo "Unbar Dashboard installed and running."
if [[ -n "$domain" ]]; then
  echo "Dashboard:    https://$domain:$dash_port"
  echo "Note: Let's Encrypt validation needs public port 80 or 443 to reach this server."
else
  echo "Dashboard:    http://${ip:-SERVER_IP}:$dash_port"
  echo "Warning: HTTP is not encrypted. Use a domain with HTTPS for safe access."
fi
echo "Local SOCKS5: 127.0.0.1:$socks_port"
echo "Service:      systemctl status unbar-dashboard"
echo "Logs:         journalctl -u unbar-dashboard -f"
[[ $migrated -eq 1 ]] && echo "Previous configuration migrated; settings and servers were kept."
[[ $fresh -eq 0 && $migrated -eq 0 ]] && echo "Existing configuration was kept."
true
