#!/bin/sh
# Loop of the "updater" service (see docker-compose.yml). Checks the repo every UPDATE_HOURS, and right away when the
# About page's "Update now" drops data/.update-now. Outcome goes to data/.update-status for the page to show.
cd "${TETHER_DIR:-$PWD}" || exit 1
mkdir -p data
(while :; do touch data/.updater-alive; sleep 10; done) & # heartbeat: tells Tether the Docker updater exists
st=data/.update-status
fail() { echo "failed:$(echo "$1" | tail -1 | cut -c1-200)" > $st; }
now() {
  echo checking > $st; rm -f data/.update-now
  out=$(auto-update.sh --check 2>&1); echo "$out"
  case "$out" in
    *"up to date"*) echo uptodate > $st; return;;
    *"update waiting"*) echo updating > $st;;
    *) fail "$out"; return;;
  esac
  out=$(auto-update.sh 2>&1); echo "$out"
  case "$out" in *"updated "*) echo done > $st;; *) fail "$out";; esac
}
# What the About page shows: is a newer version published? (same source auto-update.sh uses: the repo's branch)
info() {
  b=$(git rev-parse --abbrev-ref HEAD)
  if ! git fetch -q origin "$b" 2>/dev/null; then echo error > data/.update-info
  elif [ "$(git rev-parse HEAD)" = "$(git rev-parse FETCH_HEAD)" ]; then echo "current:$(tr -d '
 ' < internal/version/VERSION)" > data/.update-info
  else echo "new:$(git show FETCH_HEAD:internal/version/VERSION | tr -d '
 ')" > data/.update-info; fi
}
last=0; lastinfo=0
while :; do
  t=$(date +%s)
  if [ $((t-lastinfo)) -ge 30 ]; then info; lastinfo=$t; fi
  if [ -f data/.update-now ]; then now; last=$t
  elif [ $((t-last)) -ge $((${UPDATE_HOURS:-6}*3600)) ]; then auto-update.sh; last=$t
  else sleep 5; continue; fi
  # Rebuild this service itself, so a new auto-update.sh or loop takes over (a no-op if nothing changed).
  # From a helper container: recreating ourselves would kill this shell, and compose with it, before the new one starts.
  docker run -d --rm -e PWD="$PWD" -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:$PWD" -w "$PWD"     "$(docker inspect -f '{{.Config.Image}}' tether-updater)" docker compose up -d --build updater >/dev/null
done
