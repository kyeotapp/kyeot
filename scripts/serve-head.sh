#!/bin/sh
# Replaces the live server (launchd app.kyeot.server) with the current commit (HEAD). Backs up the DB and executable first.
# Stops before touching the live server when HEAD lacks commits of origin/main, or when the new binary cannot open the live DB.
#   KYEOT_SERVE_OLD=1   serve a commit that lacks some of origin/main on purpose. The DB check still applies
set -eu
SRC=$(cd "$(dirname "$0")/.." && pwd)
ROOT=${KYEOT_ROOT:-$SRC} # where data/ and bin/ are
PREFIX=$(git -C "$SRC" rev-parse --show-prefix) # server/ when inside the app repo
TS=$(date +%Y%m%d-%H%M%S) # with seconds: a retry within a minute must not overwrite the backup of the good binary
stop() { echo "serve-head: $*. The live server was not touched" >&2; exit 1; }

COMMIT=$(git -C "$SRC" rev-parse HEAD)
SHORT=$(git -C "$SRC" rev-parse --short "$COMMIT")
if [ "${KYEOT_SERVE_OLD:-}" != 1 ]; then
  git -C "$SRC" fetch -q origin +refs/heads/main:refs/remotes/origin/main || stop "could not fetch origin/main, so $SHORT may be old (KYEOT_SERVE_OLD=1 skips this check)"
  lacks=$(git -C "$SRC" rev-list --count "$COMMIT..refs/remotes/origin/main")
  [ "$lacks" = 0 ] || stop "$SHORT in $SRC lacks $lacks commit(s) of origin/main. Run this from an up-to-date checkout (KYEOT_SERVE_OLD=1 serves it anyway)"
fi

W=$(mktemp -d)/w
trap 'git -C "$SRC" worktree remove --force "$W" 2>/dev/null || true' EXIT
git -C "$SRC" worktree add -q --detach "$W" "$COMMIT"
(cd "$W/$PREFIX" && go build -ldflags "-X main.version=$(cat VERSION)" -o "$W/kyeot-new" ./cmd/kyeot && go test -count=1 ./internal/store/ ./internal/server/ >/dev/null) || stop "build or tests of $SHORT failed"
DB="$ROOT/data/kyeot.db"
BACKUP="$ROOT/data/backup-$TS.db"
[ -f "$DB" ] || stop "no DB at $DB to check the new binary against (KYEOT_ROOT is the folder with data/ and bin/)"
sqlite3 "$DB" ".backup $BACKUP" && [ "$(sqlite3 "$BACKUP" 'PRAGMA integrity_check;')" = ok ] || stop "DB backup failed ($BACKUP)"
# a binary from before check-db existed also fails here (unknown command), so it is refused too
"$W/kyeot-new" check-db "$BACKUP" || { rm -f "$BACKUP"; stop "the binary built from $SHORT cannot open the live DB"; }
cp "$ROOT/bin/kyeot" "$ROOT/bin/kyeot.bak-$TS"
cp "$W/kyeot-new" "$ROOT/bin/kyeot"
# if launchd reports re-entry avoidance (141), stop the process and let KeepAlive restart it
launchctl kickstart -k "gui/$(id -u)/app.kyeot.server" 2>/dev/null || pkill -TERM -f "^$ROOT/bin/kyeot$" || true
sleep 6
curl -fsS -m 5 http://127.0.0.1:7700/version >/dev/null || { echo "serve-head: the server does not answer after the swap. backups: data/backup-$TS.db, bin/kyeot.bak-$TS" >&2; exit 1; }
echo "server is back up. backups: data/backup-$TS.db, bin/kyeot.bak-$TS"
