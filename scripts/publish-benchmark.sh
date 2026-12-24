#!/usr/bin/env bash
# Adds the results of a benchmark to a branch that has nothing else. See
# docs/adr/0042-benchmarks.md. Changes nothing if the run is incomplete.
#
# usage: scripts/publish-benchmark.sh <folder with results> <branch>
#
# Needs Node, and the GitHub CLI with a token that may write.
set -euo pipefail

if [[ $# -ne 2 || $2 != benchmark-results* ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
results=$1
branch=$2
here=$(cd "$(dirname "$0")/.." && pwd)
url=https://github.com/Sealos/plotgres.git
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

gh auth setup-git
# A branch that cannot be read must not look like a new one, or its history would be lost.
if [[ -n $(git ls-remote --heads "$url" "refs/heads/$branch") ]]; then
	git clone --quiet --single-branch --branch "$branch" "$url" "$work"
else
	git init --quiet --initial-branch "$branch" "$work"
	git -C "$work" remote add origin "$url"
fi
node "$here/e2e/benchmark/publish.ts" "$results" "$work"
git -C "$work" add --all
git -C "$work" -c user.name='github-actions[bot]' -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
	commit --quiet --message "docs: add the results of $(date -u +%F)"
git -C "$work" push --quiet origin "HEAD:refs/heads/$branch"
