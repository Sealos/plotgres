#!/usr/bin/env bash
# Puts the archives on the draft of a release, and publishes it when all is there.
# GitHub locks the files of a published release, so nothing here changes one that is
# published. Each command can run again after it failed.
#
# usage: scripts/release.sh find TAG | attach TAG FOLDER | publish TAG [COMMIT]
#
# "find" prints published=true or published=false, and fails without a release or a
# draft. "attach" uploads the files of
# scripts/build-programs.sh and checks what arrived. "publish" checks the files again
# and makes the release public, if the tag is still at the commit that CI built. CI knows
# it from GITHUB_SHA. Only somebody who may write to the repository sees a
# draft. Needs the GitHub CLI and jq.
set -euo pipefail

if [[ "${1:-} $#" != "find 2" && "${1:-} $#" != "attach 3" && "${1:-} $#" != "publish 2" && "${1:-} $#" != "publish 3" ]]; then
	sed -n '6s/^# //p' "$0" >&2
	exit 2
fi
tag=$2
export GH_REPO=Sealos/plotgres
expected=(SHA256SUMS plotgres_darwin_arm64.tar.gz plotgres_linux_amd64.tar.gz plotgres_linux_arm64.tar.gz)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
	echo "::error::$1" >&2
	exit 1
}

# Sets state to "published" or "draft", and id to the identifier of the release.
# GitHub accepts several drafts for one tag, and its commands then take any of them.
find_release() {
	local found drafts
	found=$(gh api --paginate "repos/$GH_REPO/releases?per_page=100" |
		jq --slurp --arg tag "$tag" 'add | map(select(.tag_name == $tag)) | sort_by(.draft)')
	drafts=$(jq 'map(select(.draft)) | length' <<<"$found")
	if [[ $(jq length <<<"$found") -gt $drafts ]]; then
		state=published
	elif ((drafts == 1)); then
		state=draft
	elif ((drafts == 0)); then
		fail "$tag has no release, also no draft. Only the workflows Release and Pre-release make one, not a tag that somebody pushes. See Releases in docs/development.md."
	else
		jq --raw-output '.[].html_url' <<<"$found" >&2
		fail "$tag has $drafts drafts. Delete all but one on the page of the releases, and not the tag. Then run the failed jobs again."
	fi
	id=$(jq '.[0].id' <<<"$found")
}

# Downloads what the release has, as people will, and checks it.
check_files() {
	mkdir "$work/files"
	gh release download "$tag" --dir "$work/files" || fail "The files of $tag cannot be downloaded."
	[[ $(LC_ALL=C ls "$work/files") == "$(printf '%s\n' "${expected[@]}")" ]] ||
		fail "The draft of $tag has other files than expected: $(ls -m "$work/files")"
	[[ $(sed 's/^[0-9a-f]*  //' "$work/files/SHA256SUMS") == "$(printf '%s\n' "${expected[@]:1}")" ]] ||
		fail "SHA256SUMS does not name each archive once."
	(cd "$work/files" && sha256sum --check --strict SHA256SUMS) || fail "A file of $tag is damaged."
}

case $1 in
	find)
		find_release
		if [[ $state == published ]]; then echo "published=true"; else echo "published=false"; fi
		;;
	attach)
		find_release
		if [[ $state == published ]]; then
			echo "::notice::$tag is already published and stays as it is."
			exit
		fi
		gh release upload "$tag" "${expected[@]/#/$3/}" --clobber
		check_files
		cmp "$3/SHA256SUMS" "$work/files/SHA256SUMS" || fail "The draft of $tag has files of another build."
		echo "The draft of $tag has all files."
		;;
	publish)
		built=${3:-${GITHUB_SHA:-}}
		[[ $built =~ ^[0-9a-f]{40}$ ]] || fail "Say from which commit CI built $tag. See Releases in docs/development.md."
		find_release
		if [[ $state == published ]]; then
			echo "::notice::$tag is already published and stays as it is."
			exit
		fi
		# Until the release is published, somebody could have moved the tag.
		commit=$(gh api "repos/$GH_REPO/commits/refs/tags/$tag" --jq .sha) || fail "The tag $tag does not exist."
		if [[ $commit != "$built" ]]; then
			fail "$tag is now $commit, but the files were built from $built."
		fi
		check_files
		# GitHub drops the tag of a draft if a change does not name it. With "legacy", a
		# version that is finished late does not become the latest one again. A pre-release never does, whatever its draft says.
		kind=(--raw-field make_latest=legacy)
		if [[ $tag == *-* ]]; then kind=(--raw-field make_latest=false --field prerelease=true); fi
		gh api --method PATCH "repos/$GH_REPO/releases/$id" --field draft=false \
			--raw-field "tag_name=$tag" "${kind[@]}" --silent
		gh api "repos/$GH_REPO/releases/tags/$tag" >"$work/release"
		if [[ $(jq .immutable "$work/release") != true ]]; then
			echo "::warning::$tag can still be changed. Turn on immutable releases in the settings of the repository."
		fi
		echo "$tag is published: $(jq --raw-output .html_url "$work/release")"
		;;
esac
