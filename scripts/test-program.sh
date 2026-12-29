#!/usr/bin/env bash
# Starts the program of an archive on a clean machine and uses it: setup, sign-in, a
# connection and one question, with each of the versions of PostgreSQL. The archive of
# Linux runs in a new Debian without anything else, the one of macOS on this computer.
#
# usage: scripts/test-program.sh ARCHIVE VERSION [POSTGRES...]
#
# VERSION is what the program has to say, such as v1.2.3 or "development". Without a
# version of PostgreSQL, it only looks at the archive and at the version.
set -euo pipefail

if [[ $# -lt 2 ]]; then
	sed -n '6s/^# //p' "$0" >&2
	exit 2
fi
archive=$1
version=${2#v}
shift 2
name=$(basename "$archive" .tar.gz)
platform=${name#plotgres_}
platform=${platform/_//}
prefix="${DOCKER_PREFIX:-plotgres-dev}-program-$$"
work=$(mktemp -d)
process=

cleanup() {
	if [[ -n $process ]]; then kill "$process" 2>/dev/null || true; fi
	docker rm --force --volumes "$prefix-server" "$prefix-postgres" >/dev/null 2>&1 || true
	docker network rm "$prefix" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

fail() {
	echo "FAIL  $name: $1" >&2
	if [[ -s $work/log ]]; then tail -n 30 "$work/log" >&2; fi
	exit 1
}

tar -tzf "$archive" | LC_ALL=C sort >"$work/files"
printf '%s\n' "$name/LICENSE" "$name/README.txt" "$name/THIRD-PARTY-LICENSES.txt" "$name/plotgres" | LC_ALL=C sort | cmp - "$work/files" ||
	fail "the archive has other files"
tar -xzf "$archive" -C "$work"
cmp LICENSE "$work/$name/LICENSE" || fail "the archive has another licence"
# One of each source, and the notice of a module, which its licence wants to be passed on.
for title in 'Go 1' 'github.com/jackc/pgx/v5 v' 'CoreOS Project' 'Go fonts' 'react 1' 'Apache ECharts'; do
	grep -q "^$title" "$work/$name/THIRD-PARTY-LICENSES.txt" || fail "the licences do not have $title"
done
# The user of the container is not the one of this computer.
chmod 755 "$work" "$work/$name"

if [[ $platform == darwin/* ]]; then
	# Without the settings that this terminal may have.
	run() { env -i "$work/$name/plotgres" "$@"; }
else
	run() { docker run --rm --platform "$platform" --user 65534 --volume "$work/$name:/program:ro" debian:13-slim /program/plotgres "$@"; }
fi
said=$(run version)
[[ $said == "$version" ]] || fail "it says that it is version \"$said\", not \"$version\""
if run >"$work/log" 2>&1; then fail "it starts without settings"; fi
grep -q 'PLOTGRES_DATABASE_URL is required' "$work/log" || fail "it does not say that a setting is missing"
echo "ok    $name: version $said"

# request STATUS METHOD PATH [JSON]: leaves $work/headers and $work/body
request() {
	local status
	status=$(curl --silent --show-error --max-time 60 --request "$2" --header 'Content-Type: application/json' \
		--header "Cookie: $cookie" ${4:+--data "$4"} --dump-header "$work/headers" --output "$work/body" \
		--write-out '%{http_code}' "$url$3") || fail "$2 $3 has no answer"
	[[ $status == "$1" ]] || fail "$2 $3 answers $status: $(cat "$work/body")"
}

wait_for() { # wait_for WHAT COMMAND...
	local what=$1
	shift
	for _ in $(seq 240); do
		if "$@" >/dev/null 2>&1; then return; fi
		sleep 0.5
	done
	save_log
	fail "$what"
}

save_log() {
	if [[ -z $process ]]; then docker logs "$prefix-server" >"$work/log" 2>&1 || true; fi
}

for postgres; do
	docker network create "$prefix" >/dev/null
	docker run --detach --name "$prefix-postgres" --network "$prefix" --publish 127.0.0.1::5432 \
		--env POSTGRES_PASSWORD=made-up "postgres:$postgres-alpine" >/dev/null
	wait_for "PostgreSQL $postgres does not start" docker exec "$prefix-postgres" pg_isready -h 127.0.0.1 -U postgres
	# Plotgres refuses questions of a role that could read its own data.
	docker exec "$prefix-postgres" psql -h 127.0.0.1 -U postgres --quiet -c "CREATE ROLE reader LOGIN PASSWORD 'made-up'"

	settings=(PLOTGRES_ENCRYPTION_KEY="$(openssl rand -base64 32)")
	if [[ $platform == darwin/* ]]; then
		host=127.0.0.1
		port=$(docker port "$prefix-postgres" 5432/tcp | head -n 1 | sed 's/.*://')
		listen=127.0.0.1:${PROGRAM_PORT:-8099}
		url=http://$listen
		settings+=(PLOTGRES_DATABASE_URL="postgres://postgres:made-up@$host:$port/postgres?sslmode=disable" PLOTGRES_LISTEN_ADDRESS="$listen")
		env -i "${settings[@]}" "$work/$name/plotgres" 2>"$work/log" &
		process=$!
	else
		host=$prefix-postgres
		port=5432
		settings+=(PLOTGRES_DATABASE_URL="postgres://postgres:made-up@$host:$port/postgres?sslmode=disable")
		docker run --detach --name "$prefix-server" --platform "$platform" --network "$prefix" --publish 127.0.0.1::8080 \
			--user 65534 --read-only --cap-drop ALL --volume "$work/$name:/program:ro" "${settings[@]/#/--env=}" \
			debian:13-slim /program/plotgres >/dev/null
		url=http://$(docker port "$prefix-server" 8080/tcp | head -n 1)
	fi
	wait_for "it is not ready with PostgreSQL $postgres" curl --silent --fail "$url/readyz"
	save_log

	cookie=
	token=$(sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p' "$work/log")
	person='"email":"ada@example.com","password":"made-up password"'
	request 200 GET /
	grep -q '/assets/' "$work/body" || fail "it has no web app"
	request 201 POST /api/setup "{\"token\":\"$token\",\"name\":\"Ada\",$person}"
	request 200 POST /api/session "{$person}"
	cookie=$(tr -d '\r' <"$work/headers" | sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\).*/\1/p')
	request 201 POST /api/connections "{\"name\":\"Example\",\"host\":\"$host\",\"port\":$port,\"database\":\"postgres\",
		\"username\":\"reader\",\"password\":\"made-up\",\"tls_mode\":\"disable\",\"ca_certificate\":\"\",\"max_connections\":2,
		\"statement_timeout_seconds\":60,\"row_limit\":100,\"byte_limit_megabytes\":5,\"time_zone\":\"UTC\",
		\"default_access\":\"none\",\"expose_user_identity\":false}"
	request 201 POST /api/questions "{\"connection_id\":\"$(jq --raw-output .id "$work/body")\",\"name\":\"Answer\",\"description\":\"\",
		\"kind\":\"sql\",\"sql\":\"SELECT 6 * 7 AS answer\",\"parameters\":[],\"visualization\":{\"type\":\"table\"}}"
	request 200 POST "/api/questions/$(jq --raw-output .id "$work/body")/run" '{}'
	grep -qE '^\[ *"?42"?\]' "$work/body" || fail "the question has another answer: $(cat "$work/body")"

	if [[ -n $process ]]; then
		kill "$process"
		wait "$process" || fail "it does not end well"
		process=
	else
		docker stop "$prefix-server" >/dev/null
		[[ $(docker inspect --format '{{.State.ExitCode}}' "$prefix-server") == 0 ]] || fail "it does not end well"
		docker rm "$prefix-server" >/dev/null
	fi
	docker rm --force --volumes "$prefix-postgres" >/dev/null
	docker network rm "$prefix" >/dev/null
	echo "ok    $name: setup, sign-in and a question with PostgreSQL $postgres"
done
