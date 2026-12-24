#!/usr/bin/env bash
# Prints which two images the workflow "Benchmark" compares, as "before=..." and "after=...".
#
# For the tag of a release, that is its image and the release before it. Otherwise it is
# plotgres:dev, which has to be built, and the newest release. Needs the GitHub CLI.
#
# usage: scripts/benchmark-images.sh [tag]
set -euo pipefail

image=ghcr.io/sealos/plotgres
tag=${1:-}
releases=$(gh release list --repo Sealos/plotgres --exclude-drafts --exclude-pre-releases --limit 100 --json tagName --jq '.[].tagName')
if [[ -n $tag ]]; then
	# Everything that sorts before the tag, also if a newer release is already there.
	before=$(printf '%s\n' "$releases" "$tag" | sort --version-sort --unique | grep --fixed-strings --line-regexp --before-context=1 "$tag" | head -n 1)
	after=$image:${tag#v}
else
	before=$(sort --version-sort <<<"$releases" | tail -n 1)
	after=plotgres:dev
fi
if [[ -z $before || $before == "$tag" ]]; then
	echo "There is no release before ${tag:-this version}." >&2
	exit 1
fi
echo "before=$image:${before#v}"
echo "after=$after"
