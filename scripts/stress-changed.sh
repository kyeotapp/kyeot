#!/bin/sh
# Runs the tests a change adds or edits many times under -race, on one and several CPUs, so a new flaky test fails its PR
# instead of failing main later. Usage: sh scripts/stress-changed.sh [base-ref]   (default origin/main)
# Each package gets up to STRESS_ROUNDS rounds (default 20; a round runs on 1 and on 4 CPUs) within STRESS_SECONDS
# (default 240), and at least 3 rounds even when slow tests use up the time.
set -eu
cd "$(git rev-parse --show-toplevel)"
base=${1:-origin/main}
rounds=${STRESS_ROUNDS:-20}
budget=${STRESS_SECONDS:-240}
mb=$(git merge-base "$base" HEAD) || { echo "no merge base with $base (fetch it with full history)"; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

found=0
for dir in $(git diff --name-only "$mb" HEAD -- '*_test.go' | xargs -n1 dirname 2>/dev/null | sort -u); do
	[ -d "$dir" ] || continue
	names=$(git diff -U0 "$mb" HEAD -- "$dir"/*_test.go |
		sed -n 's/^[+ ].*func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p; s/^@@.*func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' |
		sort -u | paste -sd'|' -)
	[ -n "$names" ] || continue
	found=1
	echo "== ./$dir: $names"
	go test -race -c -o "$tmp/pkg.test" "./$dir"
	start=$(date +%s)
	n=0
	while [ "$n" -lt "$rounds" ]; do
		for cpu in 1 4; do
			if ! (cd "$dir" && "$tmp/pkg.test" -test.run "^($names)\$" -test.cpu "$cpu" -test.timeout 10m >"$tmp/out" 2>&1); then
				cat "$tmp/out"
				echo "FAIL ./$dir in round $((n + 1)) on $cpu CPU"
				exit 1
			fi
		done
		n=$((n + 1))
		if [ "$n" -ge 3 ] && [ $(($(date +%s) - start)) -ge "$budget" ]; then
			break
		fi
	done
	echo "ok ./$dir: $n rounds in $(($(date +%s) - start))s"
done
[ "$found" = 1 ] || echo "no added or edited tests"
