#!/usr/bin/env bash
# Commits the results of a benchmark to the folder benchmark on master, and nothing else. See
# docs/adr/0042-benchmarks.md. Changes nothing if the run is incomplete.
#
# usage: scripts/publish-benchmark.sh <folder with results>
#
# Needs Node, and the GitHub CLI with a token that may write. REPOSITORY is another address, to try it.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
results=$1
here=$(cd "$(dirname "$0")/.." && pwd)
url=${REPOSITORY:-https://github.com/Sealos/plotgres.git}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if [[ -z ${REPOSITORY:-} ]]; then gh auth setup-git; fi
# Somebody can merge between the clone and the push. Then the push is refused, and it begins again with the new master.
for attempt in 1 2 3 4 5; do
	rm -rf "$work/master"
	git clone --quiet --depth 1 --branch master "$url" "$work/master"
	node "$here/e2e/benchmark/publish.ts" "$results" "$work/master/benchmark"
	git -C "$work/master" add -- benchmark
	if git -C "$work/master" diff --cached --quiet; then
		echo "These results are there already."
		exit
	fi
	git -C "$work/master" -c user.name='github-actions[bot]' -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
		commit --quiet --message "docs: add the results of the benchmark of $(date -u +%F)"
	if git -C "$work/master" push --quiet origin HEAD:refs/heads/master; then
		exit
	fi
	echo "The push was refused, attempt $attempt."
	sleep $((attempt * 5))
done
echo "::error::The results could not be added. Run the failed job again."
exit 1
