#!/usr/bin/env bash
# Brings scripts/checks/times.json on master up to date with the last successful runs of CI there, if that makes the parts of the
# tests noticeably more even.
#
# usage: scripts/update-check-times.sh
#
# Needs Node, and what scripts/change-master.sh needs. With --print, it only says how uneven the parts are, and changes the file here.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
repository=${GITHUB_REPOSITORY:-Sealos/plotgres}
runs=$(mktemp -d)
trap 'rm -rf "$runs"' EXIT

# Artifacts are kept for 30 days. Five runs are enough for a median, because the machines differ.
gh run list --repo "$repository" --workflow ci.yml --branch master --event push --status success --limit 5 --json databaseId --jq '.[].databaseId' |
	while read -r run; do
		gh run download "$run" --repo "$repository" --pattern 'times-*' --dir "$runs/$run" || echo "Run $run has no times any more."
	done

if [[ ${1:-} == --print ]]; then
	node "$here/scripts/checks/times.mjs" "$runs"
	exit
fi
# shellcheck disable=SC2016 # The inner shell reads them.
"$here/scripts/change-master.sh" workflow-check-times "ci: share the tests out by new times" scripts/checks/times.json \
	bash -c 'node "$2/scripts/checks/times.mjs" "$1"' update "$runs"
