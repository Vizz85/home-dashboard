#!/usr/bin/env bash
# Nightly backup of the service's data directory to the network share
# (the USB stick on the FRITZ!Box). Run by home-dashboard-backup.timer as root.
#
# Keeps one archive per day and deletes all but the newest $KEEP. Photos are
# not in the archives (they would make each one large): they are copied once
# to <share>/photos and kept there, also after being deleted on the Pi.
# The configuration repository is skipped (it lives on GitHub) and so are the
# secrets (in /etc, saved once by hand). The result goes to the journal and
# to backup-status.json, which the status page shows.
set -euo pipefail

DATA_DIR=${DATA_DIR:-/var/lib/home-dashboard}
MOUNT=${MOUNT:-/mnt/home-dashboard-backup}
KEEP=${KEEP:-14}
SERVICE_USER=${SERVICE_USER:-home-dashboard}
STATUS=$DATA_DIR/backup-status.json

started=$(date -u +%Y-%m-%dT%H:%M:%SZ)

json_escape() { printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr '\n' ' '; }

write_status() { # ok|error, message, file, bytes
  local tmp
  tmp=$(mktemp "$DATA_DIR/.backup-status.XXXXXX")
  local last_success=""
  if [[ $1 == ok ]]; then
    last_success=$started
  elif [[ -f $STATUS ]]; then
    last_success=$(sed -n 's/.*"last_success": *"\([^"]*\)".*/\1/p' "$STATUS")
  fi
  cat >"$tmp" <<EOF
{"last_attempt": "$started", "last_success": "$last_success", "error": "$(json_escape "$2")", "file": "$(json_escape "$3")", "bytes": ${4:-0}}
EOF
  chown "$SERVICE_USER:$SERVICE_USER" "$tmp"
  chmod 0640 "$tmp"
  mv "$tmp" "$STATUS"
}

fail() {
  echo "backup failed: $1" >&2
  write_status error "$1" "" 0
  exit 1
}

# The share is mounted on demand by the automount unit; touching it mounts it.
ls "$MOUNT" >/dev/null 2>&1 || fail "network share $MOUNT not reachable"
mountpoint -q "$MOUNT" || fail "$MOUNT is not mounted"

dest=$MOUNT/backup
mkdir -p "$dest" || fail "cannot create $dest"

name=home-dashboard-$(date +%Y-%m-%d).tar.gz
tmp=$dest/.$name.partial
tar -czf "$tmp" -C "$DATA_DIR" --exclude=./config --exclude=./.ssh --exclude=./photos --exclude='./.backup-status.*' . \
  || { rm -f "$tmp"; fail "tar failed"; }
gzip -t "$tmp" || { rm -f "$tmp"; fail "archive is corrupt"; }
mv -f "$tmp" "$dest/$name" || fail "cannot move the archive into place"
bytes=$(stat -c %s "$dest/$name")

# Photos: copy originals that are not there yet. Display and thumbnail
# versions can be made again from them.
if [[ -d $DATA_DIR/photos/original ]]; then
  mkdir -p "$MOUNT/photos" || fail "cannot create $MOUNT/photos"
  for f in "$DATA_DIR"/photos/original/*; do
    [[ -f $f ]] || continue
    dst=$MOUNT/photos/$(basename "$f")
    [[ -e $dst ]] || cp --preserve=timestamps "$f" "$dst" || fail "copying $(basename "$f") failed"
  done
fi

# Keep the newest $KEEP archives.
mapfile -t old < <(ls -1 "$dest"/home-dashboard-*.tar.gz 2>/dev/null | sort -r | tail -n +"$((KEEP + 1))")
for f in "${old[@]}"; do
  rm -f -- "$f"
done

echo "backup ok: $dest/$name ($bytes bytes, ${#old[@]} old archives removed)"
write_status ok "" "$name" "$bytes"
