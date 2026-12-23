#!/usr/bin/env bash
# Runs one of several equal parts of the integration tests of a Go package, so that CI
# can share them out among machines. All parts together run every test exactly once:
# each takes every COUNTth test from the list that Go itself gives.
#
# usage: scripts/test-shard.sh PART COUNT PACKAGE [GO-TEST-ARGUMENT...]
#        scripts/test-shard.sh 2 3 ./cmd/plotgres -race
set -euo pipefail

part=$1 count=$2 package=$3
shift 3
if ! [[ $part =~ ^[1-9][0-9]*$ && $count =~ ^[1-9][0-9]*$ ]] || ((part > count)); then
	echo "There is no part $part of $count." >&2
	exit 1
fi

listed=$(go test "$@" -tags integration -list . "$package")
all=$(grep -E '^(Test|Fuzz|Example)' <<<"$listed")
chosen=$(awk -v part="$part" -v count="$count" 'NR % count == part % count' <<<"$all")
if [[ -z $chosen ]]; then
	echo "Part $part of $count has no tests." >&2
	exit 1
fi
echo "Part $part of $count: $(wc -l <<<"$chosen" | tr -d ' ') of $(wc -l <<<"$all" | tr -d ' ') tests of $package"
go test "$@" -count=1 -tags integration -run "^($(paste -sd '|' - <<<"$chosen"))\$" "$package"
