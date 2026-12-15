#!/bin/sh
# End-to-end self-update scenes with the updatetest build and a local signed fake release.
#   a  service: the old server updates itself from the app API and comes back as the new version (same PID)
#   b  service: the new version migrates and dies before serving; the next start rolls back binary and DB
#   c  by hand: same as b on a server started from a shell; the next manual start rolls back
# Usage: sh scripts/updatetest/run.sh [a b c]   (from the server folder; macOS launchd or Linux systemd --user)
# Nothing here touches a real install: its own service name (app.kyeot.updatetest), HOME, DB, and ports.
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
SRV=$(cd "$HERE/../.." && pwd)
SCENES=${*:-a b c}
ROOT=${UPDATETEST_ROOT:-$SRV/.updatetest-run}
PORT=${UPDATETEST_PORT:-7841}
RPORT=${UPDATETEST_RELEASE_PORT:-7842}
OLD=0.1.0
NEW=0.2.0
TOKEN=updatetest-owner-$(openssl rand -hex 12)
GOOS=$(go env GOOS)
GOARCH=$(go env GOARCH)
API=http://127.0.0.1:$PORT
fail=0

rm -rf "$ROOT"
mkdir -p "$ROOT/build" "$ROOT/rel"
chmod 755 "$ROOT"

say() { printf '%s\n' "$*"; }
check() { # name, then a command that must succeed
  name=$1
  shift
  if "$@"; then say "ok   $name"; else say "FAIL $name"; fail=$((fail + 1)); fi
}

say "build $OLD and $NEW (updatetest)"
(cd "$SRV" && go build -tags updatetest -ldflags "-X main.version=$OLD" -o "$ROOT/build/kyeot-$OLD" ./cmd/kyeot)
(cd "$SRV" && go build -tags updatetest -ldflags "-X main.version=$NEW" -o "$ROOT/build/kyeot-$NEW" ./cmd/kyeot)

# fake release, signed with a key made for this run
ssh-keygen -q -t ed25519 -N '' -C updatetest -f "$ROOT/key"
D="$ROOT/rel/rel/download/v$NEW"
mkdir -p "$D" "$ROOT/rel/rel/latest/download" "$ROOT/rel/notes"
cp "$ROOT/build/kyeot-$NEW" "$D/kyeot_${GOOS}_$GOARCH"
(cd "$D" && { shasum -a 256 "kyeot_${GOOS}_$GOARCH" 2>/dev/null || sha256sum "kyeot_${GOOS}_$GOARCH"; } >checksums.txt)
ssh-keygen -q -Y sign -f "$ROOT/key" -n kyeot-release "$D/checksums.txt"
echo "$NEW" >"$ROOT/rel/rel/latest/download/VERSION"
printf '{"tag_name":"v%s","body":"## Changes\\n- updatetest notes line\\n"}' "$NEW" >"$ROOT/rel/notes/v$NEW"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=127.0.0.1 \
  -keyout "$ROOT/tls.key" -out "$ROOT/tls.crt" 2>/dev/null
python3 - "$ROOT/rel" "$RPORT" "$ROOT/tls.crt" "$ROOT/tls.key" >"$ROOT/release.log" 2>&1 <<'PY' &
import http.server, functools, ssl, sys
root, port, crt, key = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4]
h = functools.partial(http.server.SimpleHTTPRequestHandler, directory=root)
s = http.server.ThreadingHTTPServer(("127.0.0.1", port), h)
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain(crt, key)
s.socket = c.wrap_socket(s.socket, server_side=True)
s.serve_forever()
PY
RELPID=$!
REL=https://127.0.0.1:$RPORT

export KYEOT_UPDATETEST_BASE="$REL/rel/download"
export KYEOT_UPDATETEST_LATEST="$REL/rel/latest/download/VERSION"
export KYEOT_UPDATETEST_NOTES="$REL/notes/v%s"
KYEOT_UPDATETEST_PUBKEY=$(cut -d' ' -f1,2 "$ROOT/key.pub")
export KYEOT_UPDATETEST_PUBKEY
export KYEOT_UPDATETEST_INSECURE=1
export KYEOT_OWNER_TOKEN=$TOKEN KYEOT_HERMES=off KYEOT_SENSORS=off KYEOT_ADDR=127.0.0.1:$PORT

HPID=""
cleanup() {
  [ -n "$HPID" ] && kill "$HPID" 2>/dev/null || true
  for s in $SCENES; do
    [ -x "$ROOT/$s/bin/kyeot" ] && HOME="$ROOT/$s/home" "$ROOT/$s/bin/kyeot" service uninstall >/dev/null 2>&1 || true
  done
  kill "$RELPID" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

api() { curl -s -H "Authorization: Bearer $TOKEN" "$@"; }
version() { curl -s "$API/version" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("version",""))' 2>/dev/null || true; }
field() { python3 -c "import json,sys; print(json.load(sys.stdin).get('$1',''))" 2>/dev/null || true; }
wait_for() { # seconds, command
  n=$1
  shift
  while [ "$n" -gt 0 ]; do
    if "$@"; then return 0; fi
    sleep 1
    n=$((n - 1))
  done
  return 1
}
is_version() { [ "$(version)" = "$1" ]; }
latest_known() { [ "$(curl -s "$API/version" | field latest)" = "$NEW" ]; }
state_is() { [ "$(api "$API/api/server/update" | field state)" = "$1" ]; }
pid_on_port() { lsof -nP -iTCP:"$PORT" -sTCP:LISTEN -t 2>/dev/null | head -1; }
schema() { python3 -c "import sqlite3,sys; print(sqlite3.connect(sys.argv[1]).execute('pragma user_version').fetchone()[0])" "$1"; }

prepare() { # scene: bin, home, data with the old version installed
  S=$1
  mkdir -p "$ROOT/$S/bin" "$ROOT/$S/home" "$ROOT/$S/data"
  chmod 755 "$ROOT/$S" "$ROOT/$S/bin"
  cp "$ROOT/build/kyeot-$OLD" "$ROOT/$S/bin/kyeot"
  export HOME="$ROOT/$S/home" KYEOT_DB="$ROOT/$S/data/kyeot.db"
  unset KYEOT_UPDATETEST_DIE_VERSION || true
}

start_service() { (cd /tmp && "$ROOT/$1/bin/kyeot" service install >"$ROOT/$1/install.log" 2>&1); }
start_hand() { (cd /tmp && exec "$ROOT/$1/bin/kyeot" >>"$ROOT/$1/server.log" 2>&1) & HPID=$!; }

update() {
  wait_for 30 latest_known || return 1
  code=$(api -o "$ROOT/$1/post.json" -w '%{http_code}' -X POST -d "{\"version\":\"$NEW\"}" "$API/api/server/update")
  [ "$code" = 202 ]
}

scene_a() {
  prepare a
  start_service a
  check "a: old server up" wait_for 30 is_version $OLD
  pid=$(pid_on_port)
  check "a: update accepted" update a
  check "a: serving $NEW" wait_for 90 is_version $NEW
  check "a: state done" wait_for 10 state_is done
  check "a: same PID after exec" [ "$(pid_on_port)" = "$pid" ]
  check "a: notes in /version" sh -c "curl -s $API/version | grep -q 'updatetest notes line'"
  check "a: kyeot.prev is the old version" sh -c "[ \"\$('$ROOT/a/bin/kyeot.prev' version 2>/dev/null)\" = $OLD ]"
  lsof -nP -p "$pid" >"$ROOT/a/lsof.txt" 2>/dev/null || true
  db=$(awk '$4 ~ /^[0-9]+[urw]$/ && $9 ~ /kyeot\.db$/' "$ROOT/a/lsof.txt" | wc -l | tr -d ' ')
  lk=$(awk '$4 ~ /^[0-9]+[urw]$/ && $9 ~ /kyeot\.db\.lock$/' "$ROOT/a/lsof.txt" | wc -l | tr -d ' ')
  check "a: after exec the DB is open once ($db) and the data lock held once ($lk)" [ "$db" = 1 ] && [ "$lk" = 1 ]
  HOME="$ROOT/a/home" "$ROOT/a/bin/kyeot" service uninstall >/dev/null 2>&1 || true
}

scene_b() {
  prepare b
  export KYEOT_UPDATETEST_DIE_VERSION=$NEW
  start_service b
  check "b: old server up" wait_for 30 is_version $OLD
  before=$(schema "$KYEOT_DB")
  check "b: update accepted" update b
  check "b: back on $OLD" wait_for 120 sh -c "[ \"\$(curl -s $API/version | python3 -c 'import json,sys; print(json.load(sys.stdin).get(\"version\",\"\"))' 2>/dev/null)\" = $OLD ] && [ \"\$(curl -s -H 'Authorization: Bearer $TOKEN' $API/api/server/update | python3 -c 'import json,sys; print(json.load(sys.stdin).get(\"state\",\"\"))' 2>/dev/null)\" = failed ]"
  check "b: reason says rolled back" sh -c "curl -s -H 'Authorization: Bearer $TOKEN' $API/api/server/update | grep -q '되돌렸어요'"
  check "b: schema back to $before" [ "$(schema "$KYEOT_DB")" = "$before" ]
  check "b: same version not offered again" sh -c "curl -s -H 'Authorization: Bearer $TOKEN' $API/api/server/update | grep -q '\"canUpdate\":false'"
  HOME="$ROOT/b/home" "$ROOT/b/bin/kyeot" service uninstall >/dev/null 2>&1 || true
}

scene_c() {
  prepare c
  export KYEOT_UPDATETEST_DIE_VERSION=$NEW
  start_hand c
  check "c: old server up" wait_for 30 is_version $OLD
  before=$(schema "$KYEOT_DB")
  check "c: update accepted" update c
  check "c: process ended after the new version died" wait_for 60 sh -c "! kill -0 $HPID 2>/dev/null"
  HPID=""
  start_hand c
  check "c: manual start is back on $OLD" wait_for 60 sh -c "[ \"\$(curl -s $API/version | python3 -c 'import json,sys; print(json.load(sys.stdin).get(\"version\",\"\"))' 2>/dev/null)\" = $OLD ]"
  check "c: state failed" wait_for 10 state_is failed
  check "c: schema back to $before" [ "$(schema "$KYEOT_DB")" = "$before" ]
  kill "$HPID" 2>/dev/null || true
  wait "$HPID" 2>/dev/null || true
  HPID=""
}

for s in $SCENES; do "scene_$s"; done
say "logs: $ROOT"
if [ "$fail" -gt 0 ]; then
  say "RESULT fail $fail"
  exit 1
fi
say "RESULT ok"
