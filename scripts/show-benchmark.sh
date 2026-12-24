#!/usr/bin/env bash
# Puts the newest results of the benchmark into docs/benchmarks.md, in the place of the
# text that says where they are. Only the workflow that publishes the website runs this, and commits nothing.
# Without results, or if GitHub does not answer, the text stays.
#
# usage: scripts/show-benchmark.sh [branch]
set -euo pipefail

page=docs/benchmarks.md
results=$(mktemp)
trap 'rm -f "$results"' EXIT
if ! curl --fail --silent --show-error --location --retry 3 --output "$results" \
	"https://raw.githubusercontent.com/Sealos/plotgres/${1:-benchmark-results}/results.md"; then
	echo "::warning::There are no results of the benchmark, so the website only says where they will be."
	exit
fi
awk -v results="$results" '
	/^<!-- results -->$/ { while ((getline line < results) > 0) print line; skip = 1; next }
	/^<!-- end of results -->$/ { skip = 0; next }
	!skip' "$page" >"$page.new"
mv "$page.new" "$page"
