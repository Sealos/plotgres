#!/usr/bin/env bash
# Publishes a packaged Helm chart, but never replaces a published version.
#
# usage: scripts/publish-chart.sh check VERSION | push VERSION PACKAGE
#
# "check" prints already=true or already=false. "push" needs Helm, signed in to the
# registry. Both need GITHUB_ACTOR and GITHUB_TOKEN.
set -euo pipefail

if [[ "${1:-} $#" != "check 2" && "${1:-} $#" != "push 3" ]]; then
	sed -n '4s/^# //p' "$0" >&2
	exit 2
fi
version=$2
repository=sealos/charts/plotgres
answer=$(mktemp)
trap 'rm -f "$answer"' EXIT

# Prints yes, no, or what the registry said if it gave no clear answer. The registry
# refuses a token that can only read a package that does not exist yet, so this asks
# for the same access as a push.
published() {
	local token status code
	token=$(curl --fail --silent --show-error --user "$GITHUB_ACTOR:$GITHUB_TOKEN" \
		"https://ghcr.io/token?service=ghcr.io&scope=repository:$repository:pull,push" |
		jq --exit-status --raw-output .token) || { echo "no token"; return; }
	status=$(curl --silent --show-error --output "$answer" --write-out '%{http_code}' \
		--header "Authorization: Bearer $token" --header 'Accept: application/vnd.oci.image.manifest.v1+json' \
		"https://ghcr.io/v2/$repository/manifests/$version") || { echo "no answer"; return; }
	code=$(jq --raw-output '.errors[0].code? // empty' "$answer" || true)
	case "$status $code" in
		"404 MANIFEST_UNKNOWN" | "404 NAME_UNKNOWN") echo no ;;
		200*) echo yes ;;
		*) echo "$status $code" ;;
	esac
}

if [[ $1 == check ]]; then
	state=$(published)
	case $state in
		yes)
			echo "already=true"
			echo "::notice::Chart $version is already published and stays as it is." >&2
			;;
		no) echo "already=false" ;;
		*)
			echo "::error::The registry gave no clear answer for chart $version: $state." >&2
			exit 1
			;;
	esac
	exit
fi

# The first push of a new package can fail after the upload, because the registry has
# not finished creating the package. Each attempt looks first: the one before may have
# succeeded without saying so.
package=$3
digest=sha256:$(sha256sum "$package" | cut -d ' ' -f 1)
for pause in 5 15 30 60 0; do
	state=$(published)
	case $state in
		yes)
			if [[ $(jq --raw-output '.layers[0].digest' "$answer") == "$digest" ]]; then
				echo "Chart $version is published."
				exit
			fi
			echo "::error::Chart $version is already published with other contents, and stays as it is."
			exit 1
			;;
		no) if helm push "$package" "oci://ghcr.io/${repository%/*}"; then exit; fi ;;
		*) echo "The registry gave no clear answer: $state." ;;
	esac
	if ((pause > 0)); then
		echo "Trying again in $pause seconds."
		sleep "$pause"
	fi
done
echo "::error::Chart $version could not be published. Run the failed job again."
exit 1
