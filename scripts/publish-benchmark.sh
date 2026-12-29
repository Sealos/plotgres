#!/usr/bin/env bash
# Adds the results of a benchmark to the folder benchmark on master, and nothing else. See docs/adr/0042-benchmarks.md.
# Changes nothing if the run is incomplete.
#
# usage: scripts/publish-benchmark.sh <folder with results>
#
# Needs Node, and what scripts/change-master.sh needs.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
here=$(cd "$(dirname "$0")/.." && pwd)
results=$(cd "$1" && pwd)
# shellcheck disable=SC2016 # The inner shell reads them.
"$here/scripts/change-master.sh" workflow-benchmark "docs: add the results of the benchmark of $(date -u +%F)" benchmark \
	bash -c 'node "$1/e2e/benchmark/publish.ts" "$2" "$3/benchmark"' publish "$here" "$results"
