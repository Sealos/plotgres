#!/usr/bin/env bash
# Puts the newest results of the benchmark, from the folder benchmark, into docs/benchmarks.md, in the place of the
# text that says where they are. Only the workflow that publishes the website runs this, and commits nothing.
#
# usage: scripts/show-benchmark.sh
set -euo pipefail

page=docs/benchmarks.md
results=benchmark/README.md
for file in "$page" "$results"; do
	if ! grep -qx '<!-- results -->' "$file"; then
		echo "::error::$file has no line that says where the results are." >&2
		exit 1
	fi
done
awk -v results="$results" '
	/^<!-- results -->$/ { while ((getline line < results) > 0) { if (found) print line; if (line == "<!-- results -->") found = 1 } skip = 1; next }
	/^<!-- end of results -->$/ { skip = 0; next }
	!skip' "$page" >"$page.new"
mv "$page.new" "$page"
