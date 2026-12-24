#!/usr/bin/env bash
# Tests the import with a real Metabase and a real Redash, and records their answers for the
# tests that need neither. See "Import from other products" in docs/development.md.
#
# usage: scripts/import-examples.sh
#        IMPORT_METABASE=v0.58-lts IMPORT_REDASH=10.1.0.b50633 scripts/import-examples.sh
#        IMPORT_PRODUCTS=redash scripts/import-examples.sh
# One product runs after the other, because Metabase alone needs 2 GB.
set -euo pipefail
cd "$(dirname "$0")/.."

export IMPORT_METABASE=${IMPORT_METABASE:-v0.66.3} IMPORT_REDASH=${IMPORT_REDASH:-26.9.0}
export IMPORT_METABASE_PORT=${IMPORT_METABASE_PORT:-3300} IMPORT_REDASH_PORT=${IMPORT_REDASH_PORT:-3301}
if [[ $IMPORT_REDASH == 10.* ]]; then
	export IMPORT_REDASH_PLATFORM=linux/amd64
fi
prefix=${DOCKER_PREFIX:-plotgres-dev}
project=${prefix}_import
compose() { docker compose --project-name "$project" --file e2e/import/compose.yaml "$@"; }
trap 'compose down --volumes --timeout 3 >/dev/null 2>&1' EXIT

# The first number of the version, without the 0 with which those of the free Metabase begin.
major() { sed -E 's/^v?(0\.)?([0-9]+).*/\2/' <<<"$1"; }
# With the arguments for docker run before the image. The key is in the environment of fill.mjs, and is not shown.
run() {
	node e2e/import/fill.mjs "$product" "http://localhost:$port" "PLOTGRES_TEST_${name}_KEY" \
		docker run --rm --network "${project}_default" --volume "$PWD:/src" --workdir /src \
		--volume "$prefix-go-mod:/go/pkg/mod" --volume "$prefix-go-build:/root/.cache/go-build" --env CGO_ENABLED=0 \
		--env "PLOTGRES_TEST_DATABASE_URL=postgres://reader:reader@shop:5432/shop?sslmode=disable" "$@" \
		"golang:$(sed -n 's/^go //p' go.mod)-alpine" go test -count=1 -v -run '^TestLive$' ./internal/importing
}
for product in ${IMPORT_PRODUCTS:-metabase redash}; do
	case $product in
	metabase) name=METABASE host=metabase:3000 port=$IMPORT_METABASE_PORT version=$IMPORT_METABASE ;;
	redash) name=REDASH host=redash:5000 port=$IMPORT_REDASH_PORT version=$IMPORT_REDASH ;;
	*) echo "IMPORT_PRODUCTS can have metabase and redash, and not $product" >&2 && exit 1 ;;
	esac
	compose up --detach --quiet-pull "$product"
	run --env "PLOTGRES_TEST_${name}_URL=http://$host" --env "PLOTGRES_TEST_${name}_KEY" --env "PLOTGRES_IMPORT_RECORD=$product-$(major "$version")"
	compose rm --stop --force "$product" >/dev/null 2>&1
done
echo "Done. Look at the changes in internal/importing/testdata."
