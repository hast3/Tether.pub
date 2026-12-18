#!/bin/sh
# Server self-update for the Docker install. The "updater" service in docker-compose.yml runs it on a timer
# (UPDATE_HOURS, see docs/install/upgrade-server.md); you can also run it by hand.
# Builds the new version first; only if the build works does it stop the server, back up data/ and .env, and swap.
# If the new server does not answer /api/version, it puts the old code back and rebuilds it.
#   tools/auto-update.sh          update if the repo has a newer commit
#   tools/auto-update.sh --check  only say whether one is waiting
set -u
# In the updater container the script lives in /usr/local/bin, so use the working dir (the mounted repo) when it is a repo.
if [ -n "${TETHER_DIR:-}" ]; then cd "$TETHER_DIR" || exit 1; elif [ ! -e .git ]; then cd "$(dirname "$0")/.." || exit 1; fi
PWD=$(pwd); export PWD # compose binds ./data by this host path, so the updater container mounts the repo at the same path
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
# Files git writes inside the updater container would be root-owned; give them back to the folder owner (not data/).
own() { find . -path ./data -prune -o -exec chown "$(stat -c %u:%g .)" {} + 2>/dev/null; }
back() { git checkout -q -B "$branch" "$old"; own; } # put the old code back (tracked files are clean, checked above)

oldver=$(cat internal/version/VERSION)
git merge -q --ff-only FETCH_HEAD || { log "cannot fast-forward; nothing changed"; exit 1; }
own
newver=$(cat internal/version/VERSION)
if ! docker compose build -q tether; then # the running server is untouched so far
  echo "$new" > $bad; back; log "new version $newver did not build; staying on $oldver"; exit 1
fi

port=$(sed -n 's/^PORT=//p' .env | tail -1 | tr -d '\r"'); port=${port:-8080}
url=${TETHER_URL:-http://localhost:$port}
up() { n=0; while [ $n -lt 30 ]; do curl -fsS "$url/api/version" >/dev/null 2>&1 && return 0; n=$((n+1)); sleep 2; done; return 1; }

mkdir -p auto-backups
docker compose stop tether && tar -czf "auto-backups/before-$newver-$(date +%Y%m%d%H%M).tgz" data .env \
  || { log "backup failed; restarting old server"; back; docker compose up -d tether; exit 1; }
ls -t auto-backups/*.tgz | tail -n +6 | xargs -r rm -f # keep the 5 newest
docker compose up -d tether
if up; then log "updated $oldver -> $newver"; exit 0; fi
log "$newver did not start; rolling back to $oldver"
echo "$new" > $bad
back; docker compose up -d --build tether
if up; then log "rolled back to $oldver (data kept: the new version only adds tables and columns)"; else log "ROLLBACK ALSO FAILED: see docker compose logs"; fi
exit 1
