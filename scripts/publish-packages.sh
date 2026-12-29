#!/usr/bin/env bash
# Publishes the packed npm packages, as the job "npm packages / build" of CI made them. A version that is there already is
# left alone, so it can be started again after a failure.
#
# usage: scripts/publish-packages.sh VERSION FOLDER [npm publish options...]
#
# VERSION is the tag, such as v1.2.3 or v1.2.3-beta.1, and has to be that of the packages in FOLDER.
set -euo pipefail

if [[ $# -lt 2 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
version=${1#v}
folder=$2
shift 2
registry=https://registry.npmjs.org

# The programs come before the core, which needs them, and the core before the frameworks.
names=(linux-x64 linux-arm64 darwin-x64 darwin-arm64 win32-x64 win32-arm64 core express fastify hono koa nestjs next)
for name in "${names[@]}"; do
	if [[ ! -f $folder/plotgres-$name-$version.tgz ]]; then
		echo "$folder has no package @plotgres/$name of version $version." >&2
		exit 1
	fi
done
if [[ $(find "$folder" -name '*.tgz' | wc -l) -ne ${#names[@]} ]]; then
	echo "$folder has a package that this script does not know." >&2
	exit 1
fi

# npm gives the tag to whoever asks for no version. So a version before a release, or a fix to an old one, gets another tag.
newest=$({ curl --fail --silent --show-error "$registry/@plotgres%2fcore" | node -e '
	const { versions } = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
	console.log(Object.keys(versions).filter((version) => !version.includes("-")).join("\n"));'; echo "$version"; } | sort -V | tail -n 1)
case $version in
	*-*) tag=next ;;
	"$newest") tag=latest ;;
	*) tag=release-${version%.*} ;;
esac
echo "The tag is $tag."

for name in "${names[@]}"; do
	status=$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' "$registry/@plotgres%2f$name/$version")
	case $status in
		200) echo "@plotgres/$name $version is there already." ;;
		404) npm publish "$folder/plotgres-$name-$version.tgz" --access public --tag "$tag" "$@" ;;
		*) echo "npm answered $status for @plotgres/$name." >&2; exit 1 ;;
	esac
done
