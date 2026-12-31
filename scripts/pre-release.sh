#!/usr/bin/env bash
# Makes the tag and the draft of a pre-release, and starts CI for the tag, which publishes it as it does a release.
# The workflow Pre-release runs this, with a version from scripts/next-pre-release.mjs or from a person. See "Pre-releases" in docs/development.md.
#
# usage: scripts/pre-release.sh VERSION [COMMIT]
#
# VERSION is such as v1.2.0-beta.1, before a version that is not released yet. COMMIT is one of master for which CI
# succeeded, and otherwise the newest of those. It can run again after it failed. Needs the GitHub CLI, curl and jq.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
version=$1
commit=${2:-}
export GH_REPO=Sealos/plotgres

fail() {
	echo "::error::$1" >&2
	exit 1
}

number='(0|[1-9][0-9]*)'
[[ $version =~ ^v$number\.$number\.$number-(alpha|beta|rc)\.$number$ ]] ||
	fail "$version is no pre-release. It has to look like v1.2.0-beta.1, with alpha, beta or rc."
target=${version%%-*}
[[ -z $commit || $commit =~ ^[0-9a-f]{40}$ ]] || fail "$commit is no commit. Give all 40 characters."

tags=$(gh api --paginate "repos/$GH_REPO/git/matching-refs/tags/v" --jq '.[].ref | ltrimstr("refs/tags/")')
stable=$({ grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' || true; } <<<"$tags" | sort --version-sort | tail -n 1)
[[ $(printf '%s\n' "$stable" "$target" | sort --version-sort | tail -n 1) == "$target" && $stable != "$target" ]] ||
	fail "$version would come before $stable, which is there already."
earlier=$({ grep -E "^v$number\.$number\.$number-(alpha|beta|rc)\.$number$" || true; } <<<"$tags" | { grep --invert-match --line-regexp --fixed-strings "$version" || true; } | sort --version-sort | tail -n 1)
[[ -z $earlier || $(printf '%s\n' "$earlier" "$version" | sort --version-sort | tail -n 1) == "$version" ]] ||
	fail "$earlier is there already, which comes after $version."

all=$(gh api --paginate "repos/$GH_REPO/releases?per_page=100" | jq --slurp add)
releases=$(jq --arg tag "$version" 'map(select(.tag_name == $tag))' <<<"$all")
[[ $(jq 'map(select(.draft | not)) | length' <<<"$releases") == 0 ]] || fail "$version is already published. Choose the next number."

# A tag that is there comes from an attempt before, and never moves.
if grep --quiet --line-regexp --fixed-strings "$version" <<<"$tags"; then
	tagged=$(gh api "repos/$GH_REPO/commits/refs/tags/$version" --jq .sha)
	[[ -z $commit || $commit == "$tagged" ]] || fail "$version is already the tag of $tagged. Choose the next number."
	commit=$tagged
	has_tag=true
fi
green=$(gh api "repos/$GH_REPO/actions/workflows/ci.yml/runs?branch=master&event=push&status=success&per_page=1${commit:+&head_sha=$commit}" --jq '.workflow_runs[0].head_sha // empty')
[[ -n $green ]] || fail "CI has not succeeded for ${commit:-any commit} on master."
commit=$green
# CI for a tag uses the workflows of its commit, and older ones cannot publish a pre-release.
gh api "repos/$GH_REPO/contents/.github/workflows/pre-release.yml?ref=$commit" --silent 2>/dev/null ||
	fail "$commit is older than the workflow Pre-release. Choose a newer commit, or wait until CI has succeeded for one."

if [[ -z ${has_tag:-} ]]; then
	# A higher version with less in it would hide from people what they had already.
	if [[ -n $earlier && $(gh api "repos/$GH_REPO/compare/refs/tags/$earlier...$commit?per_page=1" --jq .status) == behind ]]; then
		fail "$commit is older than $earlier. Choose a newer commit."
	fi
	# The workflow npm can publish a version of only the packages, which has no tag here. This package is the first one, so it is
	# there even if the others are missing.
	status=$(curl --silent --show-error --output /dev/null --write-out '%{http_code}' "${NPM_REGISTRY:-https://registry.npmjs.org}/@plotgres%2flinux-x64/${version#v}")
	case $status in
		404) ;;
		200) fail "$version is already on npm, from another build. Choose the next number." ;;
		*) fail "npm answered $status, so nobody knows whether it has $version already. Run the job again." ;;
	esac
	gh api "repos/$GH_REPO/git/refs" --raw-field "ref=refs/tags/$version" --raw-field "sha=$commit" --silent
fi
if [[ $(jq length <<<"$releases") == 0 ]]; then
	# The notes begin after the version before this one that people could get. A release comes after its pre-releases, which
	# sort would turn around without the "-z".
	previous=$({ jq --raw-output 'map(select(.draft | not) | .tag_name)[]' <<<"$all"; echo "$version-this"; } |
		sed -E 's/^(v[0-9.]+)$/\1-z/' | sort --version-sort | sed '/-this$/,$d' | tail -n 1)
	previous=${previous%-z}
	previous=${previous:-$stable}
	changes=$(gh api "repos/$GH_REPO/releases/generate-notes" --raw-field "tag_name=$version" --raw-field "previous_tag_name=$previous" --jq .body)
	notes="This version is for trying what comes in ${target#v}. Its commit has passed the same checks as a release, but what is new can still change. Nobody gets it without asking for it.

**Make a [backup](https://plotgres.com/installation/#back-up) first.** Plotgres updates its tables when it starts, and the only way back to an older version is to restore a backup.

- Docker: \`ghcr.io/sealos/plotgres:${version#v}\`
- Helm: \`--version ${version#v}\`
- npm: \`npm install @plotgres/core@${version#v}\`, and the same version of the package for your framework
- Go: \`go get github.com/Sealos/plotgres/go@$version\`, a few minutes after the rest

$changes"
	# CI attaches the files and publishes it. GitHub locks it then.
	jq --null-input --arg tag "$version" --arg commit "$commit" --arg notes "$notes" \
		'{tag_name: $tag, target_commitish: $commit, name: $tag, body: $notes, draft: true, prerelease: true, make_latest: "false"}' |
		gh api "repos/$GH_REPO/releases" --input - --silent
fi
# GitHub starts no workflow for a tag that a workflow's own token creates.
gh api "repos/$GH_REPO/actions/workflows/ci.yml/dispatches" --raw-field "ref=$version" --silent ||
	fail "Nothing builds $version yet, so it stays a draft. Run the job again."
echo "$version is the tag of $commit. CI builds and publishes it: https://github.com/$GH_REPO/actions/workflows/ci.yml?query=branch%3A$version"
