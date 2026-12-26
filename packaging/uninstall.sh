#!/usr/bin/env bash
# Unbar Dashboard uninstaller. Usage: sudo ./uninstall.sh [--purge]
set -euo pipefail
[[ $(id -u) -eq 0 ]] || { echo "Error: run with sudo/root" >&2; exit 1; }
purge=0
[[ "${1:-}" == "--purge" ]] && purge=1
systemctl disable --now unbar-dashboard 2>/dev/null || true
systemctl disable --now unbar-linux 2>/dev/null || true
rm -f /etc/systemd/system/unbar-dashboard.service /etc/systemd/system/unbar-linux.service
rm -f /usr/local/bin/unbar-dashboard /usr/local/bin/unbar-linux
systemctl daemon-reload
if [[ $purge -eq 0 && -t 0 ]]; then
  read -r -p "Delete configuration and data too? [y/N]: " answer
  [[ "$answer" =~ ^[Yy]$ ]] && purge=1
fi
if [[ $purge -eq 1 ]]; then
  rm -rf /etc/unbar-dashboard /var/lib/unbar-dashboard /etc/unbar-linux /var/lib/unbar-linux
  userdel unbar-dashboard 2>/dev/null || true
  userdel unbar-linux 2>/dev/null || true
  echo "Unbar Dashboard removed, including configuration and data."
else
  echo "Unbar Dashboard removed. Configuration kept in /etc/unbar-dashboard (reinstall keeps your settings)."
fi
