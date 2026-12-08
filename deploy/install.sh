#!/usr/bin/env bash
# One-time setup of Home Dashboard on a Raspberry Pi (Raspberry Pi OS Lite, 64-bit).
# Safe to run again: every step checks what is already in place.
#
# Run on the Pi, from the folder that deploy.sh copied there:
#   sudo ./install.sh --config-repo git@github.com:<owner>/<config-repo>.git [--secrets ~/secrets.toml]
set -euo pipefail

SERVICE_USER=home-dashboard
STATE_DIR=/var/lib/home-dashboard
CONFIG_DIR=$STATE_DIR/config
ETC_DIR=/etc/home-dashboard
KEY=$STATE_DIR/.ssh/config_deploy_key
BIN=/usr/local/bin/home-dashboard
HERE=$(cd "$(dirname "$0")" && pwd)

config_repo=""
secrets=""

usage() {
  sed -n '2,6p' "$0" | sed 's/^# \{0,1\}//'
  exit "${1:-0}"
}

while [[ $# -gt 0 ]]; do
  case $1 in
    --config-repo) config_repo=${2:?missing value for --config-repo}; shift 2 ;;
    --secrets) secrets=${2:?missing value for --secrets}; shift 2 ;;
    -h|--help) usage 0 ;;
    *) echo "unknown argument: $1" >&2; usage 2 ;;
  esac
done

[[ $EUID -eq 0 ]] || { echo "run with sudo" >&2; exit 1; }

step() { printf '\n==> %s\n' "$*"; }

step "Packages"
if ! command -v git >/dev/null; then
  apt-get update -q
  apt-get install -y -q git
fi

step "Service user and directories"
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --home-dir "$STATE_DIR" --create-home --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_USER" "$STATE_DIR"
install -d -m 0700 -o "$SERVICE_USER" -g "$SERVICE_USER" "$STATE_DIR/.ssh"
install -d -m 0750 -o root -g "$SERVICE_USER" "$ETC_DIR"

step "Secrets"
if [[ -n $secrets ]]; then
  # Readable by the service, writable only by root.
  install -m 0640 -o root -g "$SERVICE_USER" "$secrets" "$ETC_DIR/secrets.toml"
  echo "installed $ETC_DIR/secrets.toml; you can now delete $secrets"
elif [[ -f $ETC_DIR/secrets.toml ]]; then
  echo "$ETC_DIR/secrets.toml already present"
else
  echo "WARNING: no $ETC_DIR/secrets.toml yet; calendars will be skipped."
  echo "Copy yours to the Pi and run again with --secrets FILE."
fi

step "Persistent logs (max 100 MB)"
install -d -m 0755 /etc/systemd/journald.conf.d
if ! cmp -s "$HERE/journald-home-dashboard.conf" /etc/systemd/journald.conf.d/home-dashboard.conf; then
  install -m 0644 "$HERE/journald-home-dashboard.conf" /etc/systemd/journald.conf.d/home-dashboard.conf
  systemctl restart systemd-journald
fi

step "Deploy key for the configuration repository"
if [[ ! -f $KEY ]]; then
  sudo -u "$SERVICE_USER" ssh-keygen -q -t ed25519 -N "" -C "home-dashboard@$(hostname)" -f "$KEY"
fi

step "Configuration repository"
if [[ ! -d $CONFIG_DIR/.git ]]; then
  if [[ -z $config_repo ]]; then
    echo "missing --config-repo (needed for the first clone)" >&2
    exit 2
  fi
  if ! sudo -u "$SERVICE_USER" env \
      GIT_SSH_COMMAND="ssh -i $KEY -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new" \
      git clone --quiet "$config_repo" "$CONFIG_DIR"; then
    cat <<EOF

Could not clone $config_repo.
Add this public key to the repository on GitHub
(Settings > Deploy keys > Add deploy key, leave "Allow write access" OFF):

$(cat "$KEY.pub")

Then run this script again.
EOF
    exit 1
  fi
else
  echo "$CONFIG_DIR already cloned"
fi

step "systemd units"
for unit in home-dashboard.service home-dashboard-config.service home-dashboard-config.timer; do
  install -m 0644 "$HERE/systemd/$unit" "/etc/systemd/system/$unit"
done
systemctl daemon-reload
systemctl enable --now home-dashboard-config.timer
systemctl enable home-dashboard.service

step "Binary"
if [[ -x $HERE/home-dashboard ]]; then
  install -m 0755 "$HERE/home-dashboard" "$BIN"
fi
if [[ ! -x $BIN ]]; then
  echo "no $BIN yet: run 'task deploy' from your computer"
  exit 0
fi
"$BIN" version
sudo -u "$SERVICE_USER" "$BIN" validate "$CONFIG_DIR"

step "Start"
systemctl restart home-dashboard
sleep 2
systemctl --no-pager --lines=5 status home-dashboard || true
echo
echo "Done. Open http://$(hostname):8080/display on the tablet."
