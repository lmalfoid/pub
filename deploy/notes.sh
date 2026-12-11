#!/bin/sh
# Save every reader note as Markdown for the writing process:
# ../.claude/reader-notes.md (beside the manuscript). Runs the deployed
# binary as the service user, so SQLite's side files keep their owner.
set -eu
out=${1:-$(dirname "$0")/../../.claude/reader-notes.md}
ssh -o LogLevel=error go-via-web 'doas -n -u lmalfoid env DB_PATH=/var/lib/lmalfoid/pub.db /usr/local/bin/lmalfoid-pub notes' > "$out.part"
mv "$out.part" "$out"
echo "$out: $(grep -c '^### ' "$out") threads"
