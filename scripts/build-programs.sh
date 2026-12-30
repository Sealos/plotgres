#!/usr/bin/env bash
# Builds the archives of a release: the program for each platform with its licence
# and a short text, and the files SHA256SUMS and VERSION. They come from the Dockerfile of the
# image, so they have the same sources, compiler and flags. The same commit and the
# same version give the same bytes, on any machine with the same kind of processor.
#
# usage: scripts/build-programs.sh VERSION FOLDER [PLATFORM...]
#
# VERSION is the tag of a release, such as v1.2.3, or "development". The platforms
# are such as linux/arm64. Without any, it builds those of a release. The npm packages have
# more: see scripts/build-packages.sh.
set -euo pipefail

if [[ $# -lt 2 || ! $1 =~ ^(v[0-9]+\.[0-9]+\.[0-9]+.*|development)$ ]]; then
	sed -n '7s/^# //p' "$0" >&2
	exit 2
fi
version=$1
folder=$2
shift 2
if [[ $# -eq 0 ]]; then
	set -- linux/amd64 linux/arm64 darwin/arm64
fi
if [[ -n $(ls -A "$folder" 2>/dev/null) ]]; then
	echo "$folder is not empty." >&2
	exit 1
fi
mkdir -p "$folder"
folder=$(cd "$folder" && pwd)
cd "$(dirname "$0")/.."
time=$(git log -1 --format=%ct)
commit=$(git rev-parse HEAD)

# One after the other, because Docker without further setup exports only one at a time.
for platform; do
	docker buildx build --target archive --platform "$platform" --provenance=false \
		--build-arg "VERSION=$version" --build-arg "SOURCE_DATE_EPOCH=$time" \
		--output "type=local,dest=$folder" .
done
cd "$folder"
LC_ALL=C sha256sum plotgres_*.tar.gz >SHA256SUMS
# For scripts/build-packages.sh, because the names of the archives do not say it. It is no file of the release.
echo "$version $commit" >VERSION
cat SHA256SUMS
