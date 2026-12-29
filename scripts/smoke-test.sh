#!/usr/bin/env bash
# Runs a Plotgres image against a fresh PostgreSQL and checks it from outside.
# usage: scripts/smoke-test.sh IMAGE
set -euo pipefail

image=$1
prefix="${DOCKER_PREFIX:-plotgres-dev}-smoke-$$"
database="$prefix-postgres"
server="$prefix-server"
work=$(mktemp -d)
failures=0

cleanup() {
  docker rm --force --volumes "$server" "$database" >/dev/null 2>&1 || true
  docker network rm "$prefix" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

check() { # check NAME ACTUAL EXPECTED
  if [[ "$2" == "$3" ]]; then
    printf 'ok    %-52s %s\n' "$1" "$2"
  else
    printf 'FAIL  %-52s got "%s", want "%s"\n' "$1" "$2" "$3"
    failures=$((failures + 1))
  fi
}

# get PATH [CURL OPTIONS]: prints the status, or the error of curl even if a
# status was received; leaves $work/headers and $work/body
get() {
  local path=$1 result
  shift
  result=$(curl --silent --max-time 10 --dump-header "$work/headers" --output "$work/body" \
    --write-out '%{http_code}' "$@" "$url$path") || result="curl error $?"
  printf %s "$result"
}

header() {
  tr -d '\r' <"$work/headers" | awk -v name="$1:" 'tolower($1) == tolower(name) { sub(/^[^ ]* /, ""); print }'
}

wait_healthy() {
  for _ in $(seq 120); do
    case $(docker inspect --format '{{.State.Status}} {{.State.Health.Status}}' "$1") in
      *" healthy") return 0 ;;
      exited*) break ;;
    esac
    sleep 0.5
  done
  echo "$1 did not become healthy:" >&2
  docker logs --tail 50 "$1" >&2
  exit 1
}

# The server is healthy while it still migrates, so readiness comes later.
wait_ready() {
  for _ in $(seq 120); do
    if [[ $(get /readyz) == 200 ]]; then return 0; fi
    sleep 0.25
  done
}

find_url() { url="http://$(docker port "$server" 8080/tcp | head -n 1)"; }

docker network create "$prefix" >/dev/null
docker run --detach --name "$database" --network "$prefix" \
  --env POSTGRES_USER=plotgres --env POSTGRES_PASSWORD=plotgres \
  --health-cmd 'pg_isready -h 127.0.0.1 -U plotgres' --health-interval 1s --health-retries 60 \
  postgres:18-alpine >/dev/null
wait_healthy "$database"

if docker run --rm "$image" >"$work/output" 2>&1; then status=0; else status=$?; fi
check 'no configuration: exit status' "$status" 1
check 'no configuration: names the setting' "$(grep -c 'PLOTGRES_DATABASE_URL is required' "$work/output")" 1

docker run --detach --name "$server" --network "$prefix" --publish 127.0.0.1::8080 \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --env PLOTGRES_DATABASE_URL="postgres://plotgres:plotgres@$database/plotgres?sslmode=disable" \
  --env PLOTGRES_ENCRYPTION_KEY="$(openssl rand -base64 32)" \
  "$image" >/dev/null
wait_healthy "$server"
find_url
wait_ready

check 'image user' "$(docker inspect --format '{{.Config.User}}' "$image")" 65532
docker cp "$server:/THIRD-PARTY-LICENSES.txt" "$work/licences" >/dev/null
check 'licences of the server and the web app' "$(grep -cE '^(github.com/jackc/pgx/v5|react) v?[0-9]' "$work/licences")" 2
check '/healthz' "$(get /healthz)" 200
check '/readyz' "$(get /readyz)" 200

check '/' "$(get / --header 'Accept-Encoding: br')" 200
check '/ type' "$(header Content-Type)" 'text/html; charset=utf-8'
check '/ encoding' "$(header Content-Encoding)" br
check '/ caching' "$(header Cache-Control)" no-cache
check 'client route' "$(get /some/client/route)" 200
script=$(grep -o '/assets/[^"]*\.js' "$work/body" | head -n 1)
check 'script' "$(get "$script" --header 'Accept-Encoding: gzip')" 200
check 'script encoding' "$(header Content-Encoding)" gzip
check 'script caching' "$(header Cache-Control)" 'public, max-age=31536000, immutable'

check 'unknown API path' "$(get /api/unknown)" 404
check 'unknown API path type' "$(header Content-Type)" application/json
check 'missing asset' "$(get /assets/missing.js)" 404
check 'missing asset type' "$(header Content-Type)" application/json

post() { # post PATH JSON [CURL OPTIONS]
  local path=$1 body=$2
  shift 2
  get "$path" --request POST --header 'Content-Type: application/json' --data "$body" "$@"
}
session() { header Set-Cookie | sed 's/;.*//'; }
credentials() { printf '{"email":"%s@example.com","password":"smoke test password"}' "$1"; }
new_user() { # new_user NAME EXTRA_FIELD EXTRA_VALUE
  printf '{"email":"%s@example.com","name":"%s","password":"smoke test password","%s":"%s"}' "$1" "$1" "$2" "$3"
}

token=$(docker logs "$server" 2>&1 | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p')
check 'setup with a wrong token' "$(post /api/setup "$(new_user admin token wrong)")" 403
check 'setup' "$(post /api/setup "$(new_user admin token "$token")")" 201
check 'setup again' "$(post /api/setup "$(new_user other token "$token")")" 409
check 'wrong password' "$(post /api/session '{"email":"admin@example.com","password":"wrong"}')" 401
check 'sign in' "$(post /api/session "$(credentials admin)")" 200
admin=$(session)
check 'session cookie' "$(header Set-Cookie | sed 's/=[^;]*/=TOKEN/')" \
  '__Host-plotgres_session=TOKEN; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax'
check 'sign in over plain HTTP' "$(post /api/session "$(credentials admin)" --header "Origin: $url")" 403
check 'sign in over plain HTTP: explained' "$(grep -c PLOTGRES_PUBLIC_URL "$work/body")" 1
check 'create a viewer' "$(post /api/users "$(new_user viewer role viewer)" --header "Cookie: $admin")" 201
check 'create a user from another site' \
  "$(post /api/users "$(new_user evil role administrator)" --header "Cookie: $admin" --header 'Origin: https://evil.example')" 403
check 'users without a session' "$(get /api/users)" 401
check 'viewer signs in' "$(post /api/session "$(credentials viewer)")" 200
viewer=$(session)
check 'account of the viewer' "$(get /api/account --header "Cookie: $viewer")" 200
check 'users as a viewer' "$(get /api/users --header "Cookie: $viewer")" 403
check 'users as an administrator' "$(get /api/users --header "Cookie: $admin")" 200
check 'sign out' "$(get /api/session --request DELETE --header 'Content-Type: application/json' --header "Cookie: $viewer")" 204
check 'account after signing out' "$(get /api/account --header "Cookie: $viewer")" 401

sleep "${SMOKE_IDLE_SECONDS:-0}"
echo "      memory: $(docker stats --no-stream --format '{{.MemUsage}}' "$server")"
echo "      image:  $(docker image inspect --format '{{.Size}}' "$image") bytes"

docker stop "$database" >/dev/null
check '/readyz without PostgreSQL' "$(get /readyz)" 503
check '/healthz without PostgreSQL' "$(get /healthz)" 200
docker start "$database" >/dev/null
wait_healthy "$database"
check '/readyz after PostgreSQL returns' "$(get /readyz)" 200

history='SELECT count(*), max(applied_at) FROM plotgres.schema_migrations'
query() { docker exec "$database" psql -h 127.0.0.1 -U plotgres -Atc "$1"; }
before=$(query "$history")
docker stop "$server" >/dev/null
check 'exit status after SIGTERM' "$(docker inspect --format '{{.State.ExitCode}}' "$server")" 0
docker start "$server" >/dev/null
wait_healthy "$server"
find_url
wait_ready
check '/readyz after a restart' "$(get /readyz)" 200
check 'session after a restart' "$(get /api/account --header "Cookie: $admin")" 200
check 'migrations after a restart' "$(query "$history")" "$before"

if ((failures > 0)); then
  echo "$failures checks failed"
  exit 1
fi
echo "All checks passed."
