#!/usr/bin/env bash
# Copy the Pi build and the deploy files to the Pi, then install and restart.
# Run from the repository root on your computer (macOS, Linux or WSL):
#   deploy/deploy.sh [ssh-host]        default host: home-dashboard
# Usually through Task: task deploy  (or: task deploy PI_HOST=192.168.178.50)
set -euo pipefail

host=${1:-home-dashboard}
bin=bin/home-dashboard-linux-arm64
remote_dir=home-dashboard-deploy

[[ -f $bin ]] || { echo "missing $bin: run 'task build-pi' first" >&2; exit 1; }

echo "==> Copying to $host:~/$remote_dir"
ssh "$host" "mkdir -p $remote_dir/systemd"
scp -q deploy/install.sh deploy/backup.sh deploy/journald-home-dashboard.conf "$host:$remote_dir/"
scp -q deploy/systemd/* "$host:$remote_dir/systemd/"
scp -q "$bin" "$host:$remote_dir/home-dashboard"
ssh "$host" "chmod +x $remote_dir/install.sh $remote_dir/backup.sh $remote_dir/home-dashboard"

if ! ssh "$host" "systemctl cat home-dashboard.service >/dev/null 2>&1"; then
  cat <<EOF

First time on this Pi. Finish the setup there:
  ssh $host
  sudo ~/$remote_dir/install.sh --config-repo git@github.com:<owner>/<config-repo>.git --secrets ~/secrets.toml
EOF
  exit 0
fi

echo "==> Installing and restarting"
ssh -t "$host" "sudo install -m 0755 $remote_dir/home-dashboard /usr/local/bin/home-dashboard \
  && sudo install -m 0644 $remote_dir/systemd/* /etc/systemd/system/ \
  && { [ ! -d /usr/local/lib/home-dashboard ] || sudo install -m 0755 $remote_dir/backup.sh /usr/local/lib/home-dashboard/; } \
  && sudo systemctl daemon-reload \
  && sudo systemctl restart home-dashboard"

echo "==> Health check"
for _ in 1 2 3 4 5; do
  if ssh "$host" "curl -fsS http://localhost:8080/healthz" >/dev/null 2>&1; then
    ssh "$host" "/usr/local/bin/home-dashboard version"
    echo "OK: http://$host:8080/display"
    exit 0
  fi
  sleep 2
done
echo "Service not healthy. Logs: ssh $host journalctl -u home-dashboard -n 50" >&2
exit 1
