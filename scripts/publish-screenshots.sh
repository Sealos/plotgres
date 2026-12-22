#!/usr/bin/env bash
# Publishes the images and videos in a folder as an artifact of a pull request.
# Running it again replaces the artifact with a new version.
#
# usage: scripts/publish-screenshots.sh <pull request> <folder> [name]
#
# x-before.png and x-after.png appear side by side. So do x-light.png and
# x-dark.png. Everything else gets its own section, in alphabetical order.
# Needs the GitHub CLI and: gh extension install github/gh-pr-artifact
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
pull_request=$1
folder=$2
name=${3:-screenshots}

if [[ ! -d $folder ]]; then
	echo "$folder is not a folder" >&2
	exit 2
fi
repository=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
# With CDPATH set, cd could enter another folder of the same name.
unset CDPATH
cd -- "$folder"

list() { find -L . -maxdepth 1 -type f ! -name '.*' | sed 's|^./||' | LC_ALL=C sort; }

# Links in the page cannot contain spaces or most punctuation.
if unusable=$(list | grep '[^A-Za-z0-9._-]'); then
	printf 'Use only letters, digits, dots, hyphens and underscores in file names:\n%s\n' "$unusable" >&2
	exit 2
fi

page=$(mktemp "${TMPDIR:-/tmp}/screenshots.XXXXXX")
trap 'rm -f "$page"' EXIT
attachments=()

# title turns "sign-in-375" into "Sign in 375".
title() {
	local words=${1//[-_]/ }
	printf '%s%s' "$(printf '%s' "${words:0:1}" | tr '[:lower:]' '[:upper:]')" "${words:1}"
}

pair() { # <base> <extension> <left> <right>
	printf '\n## %s\n\n| %s | %s |\n|---|---|\n| ![%s, %s](%s) | ![%s, %s](%s) |\n' "$(title "$1")" \
		"$(title "$3")" "$(title "$4")" \
		"$(title "$1")" "$3" "$1-$3.$2" "$(title "$1")" "$4" "$1-$4.$2" >>"$page"
}

while IFS= read -r file; do
	base=${file%.*}
	extension=${file##*.}
	case $extension in
	png | jpg | jpeg | gif | webp | svg)
		attachments+=(--attach "$file")
		stem=${base%-*}
		case $base in
		*-before) [[ -f $stem-after.$extension ]] && pair "$stem" "$extension" before after && continue ;;
		*-after) [[ -f $stem-before.$extension ]] && continue ;;
		*-light) [[ -f $stem-dark.$extension ]] && pair "$stem" "$extension" light dark && continue ;;
		*-dark) [[ -f $stem-light.$extension ]] && continue ;;
		esac
		printf '\n## %s\n\n![%s](%s)\n' "$(title "$base")" "$(title "$base")" "$file" >>"$page"
		;;
	mp4 | mov | webm)
		attachments+=(--attach "$file")
		printf '\n## %s\n\n![](%s)\n' "$(title "$base")" "$file" >>"$page"
		;;
	*)
		echo "$file is not a supported image or video. Extensions must be lower case." >&2
		exit 2
		;;
	esac
done < <(list)

if [[ ${#attachments[@]} -eq 0 ]]; then
	echo "$folder has no images or videos" >&2
	exit 1
fi
if [[ ${#attachments[@]} -gt 100 ]]; then
	echo "An artifact takes at most 50 files; $folder has $((${#attachments[@]} / 2))" >&2
	exit 1
fi

gh pr-artifact publish "$pull_request" --repo "$repository" --name "$name" --body-file "$page" "${attachments[@]}"
