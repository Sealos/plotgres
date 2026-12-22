#!/usr/bin/env bash
# Starts Plotgres with a new PostgreSQL, sample data and one user per role, runs
# a command and removes everything. Without a command, runs until Ctrl-C.
# Use it through `make e2e-up` and `make e2e`, which set the variables.
#
# usage: scripts/e2e.sh [COMMAND [ARGUMENT...]]
#        scripts/e2e.sh --down
#
# E2E_IMAGE is an image to run instead of building one.
set -euo pipefail
cd "$(dirname "$0")/.."

: "${DOCKER_PREFIX:?}" "${E2E_PORT:?}" "${E2E_DB_PORT:?}" "${E2E_URL:?}"
project=$DOCKER_PREFIX-e2e
# Held while the environment exists, so that a second copy cannot take it over.
lock=${TMPDIR:-/tmp}/$project.lock
vite=

compose() { docker compose --project-name "$project" --file compose.e2e.yaml "$@"; }

cleanup() {
  # A second Ctrl-C must not leave half of it behind. Docker does not inherit
  # that signals are ignored, so it runs in a process group of its own.
  trap '' INT TERM HUP
  set -m
  if [[ -n $vite ]]; then kill "$vite" 2>/dev/null || true; fi
  # Removes the image only if it was built here, not one from E2E_IMAGE.
  compose --progress quiet down --volumes --rmi local --timeout 5 &
  wait $!
  rm -rf "$lock"
}

if [[ ${1:-} == --down ]]; then
  cleanup
  exit
fi

if ! mkdir "$lock" 2>/dev/null; then
  echo "$project already exists. If it is not running any more, remove it with: make e2e-down DOCKER_PREFIX=$DOCKER_PREFIX" >&2
  exit 1
fi
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

SAMPLE_TLS_PEM=$(openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=postgres \
  -addext 'subjectAltName=DNS:postgres,DNS:localhost' -keyout /dev/stdout 2>/dev/null) ||
  { echo "openssl could not create a certificate" >&2; exit 1; }
export SAMPLE_TLS_PEM

if [[ -z ${E2E_IMAGE:-} ]]; then compose build server; fi
if ! compose up --detach --wait --no-build --quiet-pull; then
  compose logs --tail 50 >&2
  exit 1
fi

# The token is logged when the migrations are done.
for _ in $(seq 240); do
  token=$(compose logs --no-log-prefix server | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p')
  if [[ -n $token ]]; then break; fi
  sleep 0.25
done
if [[ -z $token ]]; then
  echo "The server did not log a setup token:" >&2
  compose logs --tail 50 server >&2
  exit 1
fi

if [[ -n ${E2E_DEV:-} ]]; then
  if curl --silent --output /dev/null "$E2E_URL"; then
    echo "Something else already answers at $E2E_URL" >&2
    exit 1
  fi
  (cd web && PLOTGRES_DEV_PORT=$E2E_PORT PLOTGRES_DEV_WEB_PORT=$E2E_WEB_PORT exec node_modules/.bin/vite) &
  vite=$!
  curl --silent --output /dev/null --retry 60 --retry-delay 1 --retry-connrefused "$E2E_URL"
  kill -0 "$vite"
fi

SETUP_TOKEN=$token node e2e/provision.ts

if (($# > 0)); then
  "$@"
else
  echo "Press Ctrl-C to stop and remove everything. The server log follows."
  # In the background, because bash handles signals only while it waits.
  compose logs --follow --tail 0 --no-log-prefix server &
  wait $!
  echo "The server stopped." >&2
  exit 1
fi
