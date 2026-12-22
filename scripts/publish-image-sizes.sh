#!/usr/bin/env bash
# Writes the sizes of the published images into the notes of a release.
# Running it again replaces them.
#
# usage: scripts/publish-image-sizes.sh <tag> [--print]
#
# --print shows the text and changes nothing. Needs the GitHub CLI, jq and Docker
# with buildx.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || ${2:---print} != --print ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
tag=$1
repository=sealos/plotgres
image=ghcr.io/$repository
version=${tag#v}
start='<!-- image sizes -->'
end='<!-- end of image sizes -->'

megabytes() { awk -v bytes="$1" 'BEGIN { printf "%.1f MB", bytes / 1000000 }'; }

token=$(curl --fail --silent --show-error "https://ghcr.io/token?scope=repository:$repository:pull" |
	jq --exit-status --raw-output .token)

# The size of all layers after unpacking, which is what they take on a disk.
unpacked() {
	local total=0 digest size
	for digest in $(jq --raw-output '.layers[].digest' <<<"$1"); do
		size=$(curl --fail --silent --show-error --location --header "Authorization: Bearer $token" \
			"https://ghcr.io/v2/$repository/blobs/$digest" | gzip --decompress --stdout | wc -c)
		total=$((total + size))
	done
	echo "$total"
}

rows=
platforms=$(docker buildx imagetools inspect --raw "$image:$version" |
	jq --exit-status --raw-output '.manifests[] | select(.platform.os == "linux") | "\(.platform.architecture) \(.digest)"')
while read -r architecture digest; do
	manifest=$(docker buildx imagetools inspect --raw "$image@$digest")
	download=$(jq --exit-status '[.layers[].size] | add' <<<"$manifest")
	disk=$(unpacked "$manifest")
	rows+="| $architecture | $(megabytes "$download") | $(megabytes "$disk") |"$'\n'
done <<<"$platforms"

text="$start
### Image size

\`$image:$version\`

| Architecture | Download | On disk |
|---|---|---|
$rows$end"

if [[ ${2:-} == --print ]]; then
	echo "$text"
	exit
fi

notes=$(gh release view "$tag" --repo Sealos/plotgres --json body --jq .body | tr -d '\r')
if [[ $notes == *"$start"*"$end"* ]]; then
	notes=${notes%%"$start"*}${notes#*"$end"}
fi
# Command substitution drops the line breaks at the end.
notes=$(printf '%s' "$notes")
gh release edit "$tag" --repo Sealos/plotgres --notes-file - <<<"$notes

$text"
