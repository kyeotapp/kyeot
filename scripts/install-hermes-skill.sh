#!/bin/sh
# Installs the deck-ui skill into Hermes with the same rule the adapter uses (deckui.Install, via scripts/installskill):
# missing is installed, an older version is replaced after a .bak-<time> backup, a same or newer version (maybe hand-edited) is kept.
# Needs the Hermes folder (HERMES_HOME, default ~/.hermes) to exist; otherwise it is skipped.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
dest_dir="${HERMES_HOME:-$HOME/.hermes}/skills/productivity/deck-ui"
# Older installs copied examples here; kyeot's sensors now upload those bundles, so an agent must not run them
rm -rf "$dest_dir/examples"
cd "$root"
exec go run ./scripts/installskill
