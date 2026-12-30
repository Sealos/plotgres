#!/usr/bin/env bash
# Builds the npm packages, each in a folder of its own, from which `npm pack` makes a file and `npm publish` would
# publish it. The file order.txt has the names of the folders in the order in which they can be published.
#
# usage: scripts/build-packages.sh VERSION FOLDER [PROGRAMS...]
#
# VERSION is the tag of a release, such as v1.2.3, or "development". It is the version of all of them. PROGRAMS are
# folders that scripts/build-programs.sh wrote for the same version and commit. It builds the programs that are missing.
# With QUALITY=4, the packages are ready a minute or two earlier and a quarter larger, for trying something.
set -euo pipefail

if [[ $# -lt 2 || ! $1 =~ ^(v[0-9]+\.[0-9]+\.[0-9]+.*|development)$ ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
if [[ -n $(ls -A "$2" 2>/dev/null) ]]; then
	echo "$2 is not empty." >&2
	exit 1
fi
mkdir -p "$2"
version=$1
folder=$(cd "$2" && pwd)
shift 2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/programs"
wanted="$version $(git -C "$(dirname "$0")" rev-parse HEAD)"
for programs; do
	built=$(cat "$programs/VERSION") || exit 1
	if [[ $built != "$wanted" ]]; then
		echo "The programs in $programs are of \"$built\", and not of \"$wanted\"." >&2
		exit 1
	fi
	(cd "$programs" && sha256sum --check --quiet SHA256SUMS) || exit 1
done
# Every platform for which there is a package: node/scripts/pack.ts has their names in npm.
missing=()
for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
	archive=plotgres_${platform/\//_}.tar.gz
	for programs; do
		if [[ -f $programs/$archive ]]; then cp "$programs/$archive" "$work/programs/"; fi
	done
	if [[ ! -f $work/programs/$archive ]]; then missing+=("$platform"); fi
done
cd "$(dirname "$0")/.."
if [[ ${#missing[@]} -gt 0 ]]; then
	scripts/build-programs.sh "$version" "$work/new" "${missing[@]}"
	mv "$work"/new/*.tar.gz "$work/programs/"
fi
docker buildx build --target packages --provenance=false --build-arg "VERSION=$version" --build-arg "COMMIT=${wanted#* }" ${QUALITY:+--build-arg "QUALITY=$QUALITY"} \
	--build-context "programs=$work/programs" --output "type=local,dest=$folder" .
du -sh "$folder"/*/
