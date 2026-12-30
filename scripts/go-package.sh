#!/usr/bin/env bash
# Makes the commit of the Go package for a release, and its tag go/VERSION, in the repository around this file. It pushes nothing.
#
# usage: scripts/go-package.sh VERSION WEB-APP LICENCES
#        scripts/go-package.sh v1.2.3 web/dist bin/web-licences.txt
#
# HEAD has to be the commit of the tag VERSION, whose code the package then needs. "make build-web" writes WEB-APP and LICENCES.
# The commit is on no branch: only the tag leads to it. It has what master does not:
#
#   go/webapp                     the built web app, in place of the page that says that it is missing
#   go/THIRD-PARTY-LICENSES.txt   the licences of what is in it
#   go/go.mod, go/go.sum          this VERSION of the main module, and no "replace"
#
# It also leaves out .github/workflows. GitHub lets no workflow push a commit whose workflows are not those of master at that
# moment, and master can have others by then. Go takes only the folder go.
#
# Go fetches the main module to write its checksum, so the tag VERSION has to be on GitHub already. Needs Go and Git.
set -euo pipefail

if [[ $# -ne 3 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
	sed -n '4,5s/^# //p' "$0" >&2
	exit 2
fi
version=$1
webapp=$(cd "$2" && pwd)
licences=$(cd "$(dirname "$3")" && pwd)/$(basename "$3")
cd "$(dirname "$0")/.."
main=github.com/Sealos/plotgres

fail() {
	echo "$1" >&2
	exit 1
}

[[ $(git rev-parse "refs/tags/$version^{commit}") == "$(git rev-parse HEAD)" ]] || fail "HEAD is not the commit of the tag $version."
[[ -z $(git status --porcelain --untracked-files=no) ]] || fail "There are changes that are not in a commit."
! git rev-parse --quiet --verify "refs/tags/go/$version" >/dev/null || fail "The tag go/$version exists. Go never forgets a version, so make a new one."
for name in index.html shared.html assets; do
	[[ -e $webapp/$name ]] || fail "$webapp has no $name, so it is not the built web app."
done
[[ -s $licences ]] || fail "$licences is empty."

git checkout --quiet --detach
rm -rf go/webapp
cp -R "$webapp" go/webapp
{
	printf 'The web app of Plotgres contains the software below, under these licences. That of Plotgres is in the file LICENSE.\n\n'
	cat "$licences"
} >go/THIRD-PARTY-LICENSES.txt

# Everything before the "replace" that belongs to it is a comment about master.
(
	cd go
	# Straight from GitHub, because the proxy of Go can remember for half an hour that there was no such version.
	export GOPRIVATE=$main GOFLAGS=-mod=mod GOWORK=off
	sed '/^\/\/ The commit of a release/d' go.mod >go.mod.new
	mv go.mod.new go.mod
	go mod edit -dropreplace "$main" -require "$main@$version"
	go mod tidy
	go mod verify >/dev/null
	go vet .
)
grep -q "^$main $version h1:" go/go.sum || fail "go/go.sum has no checksum of $main $version."
! grep -q '^replace' go/go.mod || fail "go/go.mod still replaces a module."

git rm -r --quiet .github/workflows
git add --force go/webapp go/THIRD-PARTY-LICENSES.txt go/go.mod go/go.sum
[[ -z $(git diff --name-only --cached -- . ':!go/webapp' ':!go/THIRD-PARTY-LICENSES.txt' ':!go/go.mod' ':!go/go.sum' ':!.github/workflows') ]] || fail "The commit would change something else."
git commit --quiet --message "chore: the Go package $version with its web app"
git tag "go/$version"
git show --stat=100 --format='%H %s' HEAD | sed -n '1,2p;$p'
