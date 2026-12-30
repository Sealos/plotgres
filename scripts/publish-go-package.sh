#!/usr/bin/env bash
# Pushes the tag go/VERSION of the Go package, which scripts/go-package.sh has made and scripts/test-go-package.sh has tried.
#
# usage: scripts/publish-go-package.sh VERSION BUNDLE WEB-APP
#
# BUNDLE is the file of "git bundle" with the tag, and WEB-APP the folder with the web app of this version. HEAD has to be the
# commit of the tag VERSION. Go keeps the first commit that it sees for a version, for everybody and for ever. So this looks at
# everything again, pushes only a tag that is not there, and never moves one. It can run again: the same package is fine.
set -euo pipefail

if [[ $# -ne 3 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ ]]; then
	sed -n '4s/^# //p' "$0" >&2
	exit 2
fi
version=$1
bundle=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
webapp=$(cd "$3" && pwd)
cd "$(dirname "$0")/.."
main=github.com/Sealos/plotgres
tag=refs/tags/go/$version

fail() {
	echo "::error::$1" >&2
	exit 1
}

head=$(git rev-parse HEAD)
released=$(git ls-remote origin "refs/tags/$version" | cut -f 1)
[[ $released == "$head" ]] || fail "On GitHub, $version is ${released:-missing}, and this is $head."
git fetch --quiet --no-tags "$bundle" "$tag"
commit=$(git rev-parse FETCH_HEAD)
[[ $(git rev-list --no-walk --parents "$commit") == "$commit $head" ]] || fail "$commit does not come right after $version."
others=$(git diff --name-only "$head" "$commit" -- . ':!go/webapp' ':!go/THIRD-PARTY-LICENSES.txt' ':!go/go.mod' ':!go/go.sum' ':!.github/workflows')
[[ -z $others ]] || fail "The package changes other files too: $others"
# See scripts/go-package.sh.
workflows=$(git ls-tree "$commit" .github/workflows)
[[ -z $workflows ]] || fail "The package has workflows, so GitHub would refuse it."
content=$(git ls-tree -r "$commit" go/)
[[ -n $content && -z $(sed -E '/^100(644|755) blob /d' <<<"$content") ]] || fail "The package has something that is no file."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
git archive "$commit" go | tar -x -C "$work"
diff -r "$webapp" "$work/go/webapp" || fail "The package has another web app than $version."
[[ -s $work/go/THIRD-PARTY-LICENSES.txt ]] || fail "The package has no licences."
! grep -Eq '^[[:space:]]*replace|=>' "$work/go/go.mod" || fail "go.mod still replaces a module."
# On a line of its own, or in the brackets of "require".
[[ $(grep -Ec "^(require )?[[:space:]]*$main $version\$" "$work/go/go.mod") == 1 ]] || fail "go.mod does not need $main $version."
grep -q "^$main $version h1:" "$work/go/go.sum" || fail "go.sum has no checksum of $main $version."

there=$(git ls-remote origin "$tag" | cut -f 1)
if [[ -n $there ]]; then
	git fetch --quiet --no-tags --depth 1 origin "$tag"
	[[ $(git rev-parse 'FETCH_HEAD^{tree}') == "$(git rev-parse "$commit^{tree}")" ]] ||
		fail "go/$version is there already, with other contents, and stays as it is. Go needs a new version."
	echo "::notice::go/$version is there already, with the same contents."
	exit
fi
# Without --force, GitHub refuses a tag that somebody has pushed in between.
git push origin "$commit:$tag"
