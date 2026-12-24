#!/usr/bin/env bash
# Tests the import with a real Metabase and a real Redash, and records their answers for the
# tests that need neither. See "Import from other products" in docs/development.md.
#
# usage: scripts/import-examples.sh
#        IMPORT_METABASE=v0.58-lts IMPORT_REDASH=10.1.0.b50633 scripts/import-examples.sh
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

compose up --detach --quiet-pull
keys=$(node e2e/import/fill.mjs "http://localhost:$IMPORT_METABASE_PORT" "http://localhost:$IMPORT_REDASH_PORT")
metabase_key=$(sed -n 's/^METABASE_KEY=//p' <<<"$keys")
redash_key=$(sed -n 's/^REDASH_KEY=//p' <<<"$keys")

# The first number of the version, without the 0 with which those of the free Metabase begin.
major() { sed -E 's/^v?(0\.)?([0-9]+).*/\2/' <<<"$1"; }
run() {
	docker run --rm --network "${project}_default" --volume "$PWD:/src" --workdir /src \
		--volume "$prefix-go-mod:/go/pkg/mod" --volume "$prefix-go-build:/root/.cache/go-build" --env CGO_ENABLED=0 \
		--env "PLOTGRES_TEST_DATABASE_URL=postgres://reader:reader@shop:5432/shop?sslmode=disable" "$@" \
		"golang:$(sed -n 's/^go //p' go.mod)-alpine" go test -count=1 -v -run '^TestLive$' ./internal/importing
}
run --env PLOTGRES_TEST_METABASE_URL=http://metabase:3000 --env "PLOTGRES_TEST_METABASE_KEY=$metabase_key" --env "PLOTGRES_IMPORT_RECORD=metabase-$(major "$IMPORT_METABASE")"
run --env PLOTGRES_TEST_REDASH_URL=http://redash:5000 --env "PLOTGRES_TEST_REDASH_KEY=$redash_key" --env "PLOTGRES_IMPORT_RECORD=redash-$(major "$IMPORT_REDASH")"
echo "Both were read. Look at the changes in internal/importing/testdata."
