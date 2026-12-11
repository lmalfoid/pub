#!/bin/sh
# Copy the newest daily database backup off the host (run from your machine;
# schedule it with cron or a systemd timer). Usage: deploy/pull-backup.sh [dir]
# The copy holds reader notes and sessions: keep it out of the repo.
set -eu
dest=${1:-$HOME/backups/lmalfoid}
mkdir -p "$dest"
name=$(ssh -o LogLevel=error go-via-web 'doas -n ls /var/lib/lmalfoid/backups' | grep '^pub-.*\.db$' | sort | tail -1)
[ -n "$name" ] || { echo "no backup on the host yet" >&2; exit 1; }
ssh -o LogLevel=error go-via-web "doas -n cat /var/lib/lmalfoid/backups/$name" > "$dest/$name.part"
mv "$dest/$name.part" "$dest/$name"
ls "$dest" | grep '^pub-.*\.db$' | sort | head -n -30 | while read -r f; do rm -f "$dest/$f"; done
echo "$dest/$name"
