#!/bin/sh
# Opt-in server self-update for the Docker install. Run it from cron or a systemd timer (see docs/install/upgrade-server.md).
# Builds the new version first; only if the build works does it stop the server, back up data/ and .env, and swap.
# If the new server does not answer /api/version, it puts the old code back and rebuilds it.
#   tools/auto-update.sh          update if the repo has a newer commit
#   tools/auto-update.sh --check  only say whether one is waiting
set -u
cd "$(dirname "$0")/.."
log() { echo "$(date '+%F %T') auto-update: $*"; }
mkdir -p data; exec 9>data/.auto-update.lock
if command -v flock >/dev/null && ! flock -n 9; then log "another update is running"; exit 0; fi

[ -z "$(git status --porcelain --untracked-files=no)" ] || { log "skipped: you edited tracked files (git status)"; exit 1; }
branch=$(git rev-parse --abbrev-ref HEAD); old=$(git rev-parse HEAD)
git fetch -q origin "$branch" || { log "fetch failed"; exit 1; }
[ "$old" != "$(git rev-parse FETCH_HEAD)" ] || { log "up to date ($(cat internal/version/VERSION))"; exit 0; }
new=$(git rev-parse FETCH_HEAD); bad=data/.auto-update-failed
[ "$(cat $bad 2>/dev/null)" != "$new" ] || { log "skipped: $new already failed here; waiting for a newer commit"; exit 0; }
[ "${1:-}" != "--check" ] || { log "update waiting"; exit 0; }
back() { git checkout -q -B "$branch" "$old"; } # put the old code back (tracked files are clean, checked above)

oldver=$(cat internal/version/VERSION)
git merge -q --ff-only FETCH_HEAD || { log "cannot fast-forward; nothing changed"; exit 1; }
newver=$(cat internal/version/VERSION)
if ! docker compose build -q; then # the running server is untouched so far
  echo "$new" > $bad; back; log "new version $newver did not build; staying on $oldver"; exit 1
fi

port=$(sed -n 's/^PORT=//p' .env | tail -1 | tr -d '\r"'); port=${port:-8080}
up() { n=0; while [ $n -lt 30 ]; do curl -fsS "http://localhost:$port/api/version" >/dev/null 2>&1 && return 0; n=$((n+1)); sleep 2; done; return 1; }

mkdir -p ../tether-auto-backups
docker compose stop && tar -czf "../tether-auto-backups/before-$newver-$(date +%Y%m%d%H%M).tgz" data .env \
  || { log "backup failed; restarting old server"; back; docker compose up -d; exit 1; }
ls -t ../tether-auto-backups/*.tgz | tail -n +6 | xargs -r rm -f # keep the 5 newest
docker compose up -d
if up; then log "updated $oldver -> $newver"; exit 0; fi
log "$newver did not start; rolling back to $oldver"
echo "$new" > $bad
back; docker compose up -d --build
if up; then log "rolled back to $oldver (data kept: the new version only adds tables and columns)"; else log "ROLLBACK ALSO FAILED: see docker compose logs"; fi
exit 1
