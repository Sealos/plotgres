#!/usr/bin/env bash
# Builds the npm packages, each in a folder of its own, from which `npm pack` makes a file and `npm publish` would
# publish it. The file order.txt has the names of the folders in the order in which they can be published.
#
# usage: scripts/build-packages.sh VERSION FOLDER
#
# VERSION is the tag of a release, such as v1.2.3, or "development". It is the version of all of them.
set -euo pipefail

if [[ $# -ne 2 || ! $1 =~ ^(v[0-9]+\.[0-9]+\.[0-9]+.*|development)$ ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
if [[ -n $(ls -A "$2" 2>/dev/null) ]]; then
	echo "$2 is not empty." >&2
	exit 1
fi
mkdir -p "$2"
folder=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."
docker buildx build --target packages --provenance=false --build-arg "VERSION=$1" --output "type=local,dest=$folder" .
du -sh "$folder"/*/
