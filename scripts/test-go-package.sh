#!/usr/bin/env bash
# Tests the Go package and its examples, and then fetches it as people do, from a Git repository with the tags of a release, builds the example with net/http of the
# guide with it, and signs in there. What it fetches is the last commit of this repository, and
# no tag or commit leaves the computer.
#
# usage: scripts/test-go-package.sh [VERSION]    After "make build-web". TEST_POSTGRES is a version of PostgreSQL, 19 without it.
#
# With VERSION, it tries the tag go/VERSION that scripts/go-package.sh has made here, before anybody pushes it. HEAD has to be the
# commit of the tag VERSION again.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ -d web/dist && -f bin/web-licences.txt ]] || {
	echo "Run make build-web first." >&2
	exit 1
}
prefix="${DOCKER_PREFIX:-plotgres-dev}"
name="$prefix-go-package"
version=${1:-v0.99.0} # The other one is a number that no release has.
work=$(mktemp -d)
image=golang:$(sed -n 's/^go //p' go.mod)-alpine

cleanup() {
	docker rm --force --volumes "$name-postgres" "$name-go" >/dev/null 2>&1 || true
	docker network rm "$name" >/dev/null 2>&1 || true
	# The files of the container belong to root on Linux.
	docker run --rm --volume "$work:/work" "$image" sh -c 'rm -rf /work/* /work/.[!.]*' || true
	rm -rf "$work"
}
trap cleanup EXIT
docker rm --force --volumes "$name-postgres" "$name-go" >/dev/null 2>&1 || true
docker network rm "$name" >/dev/null 2>&1 || true
docker network create "$name" >/dev/null

git clone --quiet --no-hardlinks . "$work/repository"
if [[ -z ${1:-} ]]; then git -C "$work/repository" tag --force "$version" >/dev/null; fi
mkdir "$work/program" "$work/built"
cp -R web/dist "$work/built/webapp"
cp bin/web-licences.txt "$work/built/"
cp go/examples/nethttp/main.go "$work/program/"

docker run --detach --name "$name-postgres" --network "$name" --env POSTGRES_PASSWORD=made-up \
	"postgres:${TEST_POSTGRES:-19}-alpine" -c fsync=off >/dev/null
docker run --detach --init --name "$name-go" --network "$name" --volume "$work:/work" --volume "$PWD:/src:ro" \
	--volume "$prefix-go-mod:/downloads" --volume "$prefix-go-build:/root/.cache/go-build" --env CGO_ENABLED=0 \
	--env "PLOTGRES_TEST_DATABASE_URL=postgres://postgres:made-up@$name-postgres:5432/postgres?sslmode=disable" \
	"$image" sleep 3600 >/dev/null
# Over TCP, because the temporary server of the first start has only a socket.
for _ in $(seq 240); do
	if docker exec "$name-postgres" pg_isready --quiet --host 127.0.0.1 --username postgres; then break; fi
	sleep 0.5
done
within() { docker exec "$name-go" sh -euc "$1"; }

within "apk add --quiet bash git
	git config --global safe.directory '*'
	git config --global user.name Test
	git config --global user.email test@example.com
	git config --global advice.detachedHead false
	git config --global url.file:///work/repository.insteadOf https://github.com/Sealos/plotgres"
if [[ -z ${1:-} ]]; then
	echo "The package and its examples, with PostgreSQL ${TEST_POSTGRES:-19}:"
	within 'cd /src/go && go test -count=1 -tags integration ./... && cd examples && go test -count=1 -tags integration . && go vet ./...'
fi

# A cache of its own, because this version has other code each time. The name differs too: Go remembers what is in a folder of a
# module, which never changes otherwise. The other modules can come from the usual cache.
folder=/modules-$(date +%s)
modules='export GOMODCACHE='$folder' GOPRIVATE=github.com/Sealos/plotgres GOPROXY=file:///downloads/cache/download,https://proxy.golang.org,direct'
if [[ -z ${1:-} ]]; then
	within "$modules; /work/repository/scripts/go-package.sh $version /work/built/webapp /work/built/web-licences.txt"
fi
[[ -z $(git -C "$work/repository" diff --name-only "$version" "go/$version" | grep -Ev '^(go|\.github/workflows)/') ]]

echo "A new program fetches $version, without a build tag:"
within "$modules; cd /work/program
	go mod init example.com/program 2>/dev/null
	go get github.com/Sealos/plotgres/go@$version 2>&1 | grep -v downloading
	go build -o program .
	ls -l program | awk '{ print \"The program has \" int(\$5 / 1000000) \" MB\" }'
	folder=\$(go list -m -f '{{.Dir}}' github.com/Sealos/plotgres/go)
	cmp \"\$folder/LICENSE\" /src/LICENSE
	diff -r \"\$folder/webapp\" /work/built/webapp
	grep -q MIT \"\$folder/THIRD-PARTY-LICENSES.txt\"
	du -sm $folder/cache/download/github.com/\!sealos | awk '{ print \"Both modules are \" \$1 \" MB to download\" }'"
echo "The program with a database of its own:"
within 'cd /src/go/examples && PLOTGRES_TEST_PROGRAM=/work/program/program go test -count=1 -tags integration -run TestTheProgramOfARelease -v .' </dev/null
