#!/usr/bin/env bash
# Installs the packed npm packages into an empty folder, as people do, and tests them there against PostgreSQL.
#
# usage: scripts/test-node.sh FOLDER [TEST...]
#
# FOLDER is what scripts/build-packages.sh wrote, or has the files that npm packed from it. The tests are files in node/test, without any those that need no large
# framework. TEST_RUN_AS=webassembly tests the WebAssembly in place of the program. They have Plotgres below /analytics, or
# at the root of the host with an empty TEST_PATH.
set -euo pipefail

if [[ $# -lt 1 ]]; then
	sed -n '4s/^# //p' "$0" >&2
	exit 2
fi
cd "$(dirname "$0")/.."
export TEST_PATH=${TEST_PATH-/analytics}
packages=$(cd "$1" && pwd)
shift
if [[ $# -eq 0 ]]; then set -- whole.test.ts due-work.test.ts frameworks.test.ts program.test.ts; fi
export TEST_RUN_AS=${TEST_RUN_AS:-program}
prefix="${DOCKER_PREFIX:-plotgres-dev}-packages"
work=$(mktemp -d)

cleanup() {
	docker rm --force --volumes "$prefix-postgres" "$prefix-oidc" >/dev/null 2>&1 || true
	if [[ -z ${KEEP:-} ]]; then rm -rf "$work"; else echo "The installed packages are in $work"; fi
}
trap cleanup EXIT

# An authority that only Node trusts, through NODE_EXTRA_CA_CERTS, and a certificate for PostgreSQL and the email server.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj '/CN=Made-up authority' \
	-keyout "$work/authority.key" -out "$work/authority.pem" 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj '/CN=localhost' \
	-keyout "$work/server.key" -out "$work/server.csr" 2>/dev/null
printf 'subjectAltName=DNS:localhost\nbasicConstraints=CA:FALSE\n' >"$work/extensions"
openssl x509 -req -in "$work/server.csr" -CA "$work/authority.pem" -CAkey "$work/authority.key" -CAcreateserial \
	-days 2 -extfile "$work/extensions" -out "$work/server.pem" 2>/dev/null
chmod 755 "$work"
chmod 644 "$work"/server.*

docker rm --force --volumes "$prefix-postgres" "$prefix-oidc" >/dev/null 2>&1 || true
docker run --detach --name "$prefix-postgres" --publish "127.0.0.1:${TEST_DB_PORT:-}:5432" --volume "$work:/certificates:ro" \
	--env POSTGRES_PASSWORD=made-up --entrypoint sh "postgres:${TEST_POSTGRES:-19}-alpine" -euc '
		install -o postgres -m 600 /certificates/server.key /certificates/server.pem /tmp/
		exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/server.pem -c ssl_key_file=/tmp/server.key \
			-c max_connections=300 -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c log_connections=on' >/dev/null
oidc=${TEST_OIDC_PORT:-5576}
docker run --detach --name "$prefix-oidc" --publish "127.0.0.1:$oidc:$oidc" --volume "$PWD/e2e/openid:/etc/plotgres:ro" \
	--env "OIDC_ISSUER=http://localhost:$oidc/dex" --env "OIDC_PORT=$oidc" --env PLOTGRES_ORIGIN="http://127.0.0.1:${TEST_PORT:-5577}$TEST_PATH" \
	"$(sed -n 's/^ *image: \(.*dexidp.*\)$/\1/p' compose.dev.yaml)" dex serve /etc/plotgres/dex.yaml >/dev/null
port=$(docker port "$prefix-postgres" 5432/tcp | head -n 1 | sed 's/.*://')
for _ in $(seq 240); do
	if docker exec "$prefix-postgres" pg_isready --quiet --host 127.0.0.1 --username postgres; then break; fi
	sleep 0.5
done

mkdir "$work/files"
if [[ -f $packages/order.txt ]]; then
	while read -r name; do
		npm pack --silent --pack-destination "$work/files" "$packages/$name" >/dev/null
	done <"$packages/order.txt"
else
	cp "$packages"/*.tgz "$work/files/"
fi
ls -l "$work/files"

export TEST_DATABASE_URL="postgres://postgres:made-up@localhost:$port/postgres?sslmode=disable"
export TEST_PSQL="[\"docker\",\"exec\",\"$prefix-postgres\",\"psql\",\"--host\",\"127.0.0.1\",\"--username\",\"postgres\"]"
export TEST_CERTIFICATES="$work" TEST_OIDC_ISSUER="http://localhost:$oidc/dex" TEST_PORT="${TEST_PORT:-5577}"
export NODE_NO_WARNINGS=1
node node/test/install.ts "$work/files" "$work/installed" "$@"
cd "$work/installed"
# A test that hangs ends after three minutes and says so, also if it leaves something open.
limits=(--test-timeout=180000 --test-force-exit)
# program.test.ts takes the program away for a moment, which the others need.
together=()
for test; do
	if [[ $test != program.test.ts ]]; then together+=("$test"); fi
done
if [[ ${#together[@]} -gt 0 ]]; then node --test --test-concurrency=2 "${limits[@]}" "${together[@]}"; fi
if [[ ${#together[@]} -lt $# && $TEST_RUN_AS == program ]]; then node --test "${limits[@]}" program.test.ts; fi
