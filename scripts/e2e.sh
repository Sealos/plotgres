#!/usr/bin/env bash
# Starts Plotgres with a new PostgreSQL and sample data, runs a command and removes
# everything. The command gets the token for the first-run setup as SETUP_TOKEN.
# Without a command, creates one user per role and runs until Ctrl-C.
# Use it through `make e2e-up` and `make e2e`, which set the variables.
#
# usage: scripts/e2e.sh [COMMAND [ARGUMENT...]]
#        scripts/e2e.sh --down
#
# E2E_IMAGE is an image to run instead of building one. With E2E_PATH=/analytics, Plotgres is below that path.
set -euo pipefail
cd "$(dirname "$0")/.."

: "${DOCKER_PREFIX:?}" "${E2E_PROJECT:?}" "${E2E_PORT:?}" "${E2E_DB_PORT:?}" "${E2E_OIDC_PORT:?}" "${E2E_SAML_PORT:?}" "${E2E_URL:?}"
project=$E2E_PROJECT
# Held while the environment exists, so that a second copy cannot take it over.
# Not in TMPDIR, which can differ between two copies that use the same Docker.
lock=/tmp/$project.lock
vite=

# Without the file .env, which Compose would read but this script does not.
compose() { docker compose --env-file /dev/null --project-name "$project" --file compose.e2e.yaml "$@"; }

cleanup() {
  # A second Ctrl-C must not leave half of it behind. Docker does not inherit
  # that signals are ignored, so it runs in a process group of its own.
  trap '' INT TERM HUP
  set -m
  if [[ -n $vite ]]; then kill "$vite" 2>/dev/null || true; fi
  # Removes the image only if it was built here, not one from E2E_IMAGE.
  compose --progress quiet down --volumes --rmi local --timeout 5 &
  wait $!
  rm -rf "$lock" ${E2E_CA_DIR:+"$E2E_CA_DIR"}
}

if [[ ${1:-} == --down ]]; then
  cleanup
  exit
fi

already_exists() {
  echo "$project already exists. If it is not running any more, remove it with: make e2e-down DOCKER_PREFIX=$DOCKER_PREFIX" >&2
  exit 1
}

in_docker() {
  local filter=label=com.docker.compose.project=$project
  docker container ls --all --quiet --filter "$filter" &&
    docker network ls --quiet --filter "$filter" &&
    docker volume ls --quiet --filter "$filter"
}

fail() { # fail MESSAGE [SERVICE]: also prints the end of the log
  echo "$1" >&2
  compose logs --tail 50 ${2:+"$2"} >&2
  exit 1
}

if [[ -n ${E2E_PATH:-} && ${E2E_DEV:-} == 1 ]]; then
  echo "The web app from Vite is always at the root of its host. Leave out E2E_PATH or DEV=1." >&2
  exit 1
fi

mkdir "$lock" 2>/dev/null || already_exists
# Whatever Docker already has belongs to another copy, so only the lock is removed.
trap 'rmdir "$lock"' EXIT
existing=$(in_docker)
if [[ -n $existing ]]; then already_exists; fi

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

SAMPLE_TLS_PEM=$(openssl req -x509 -newkey rsa:2048 -nodes -days 7 -subj /CN=postgres \
  -addext 'subjectAltName=DNS:postgres,DNS:mail,DNS:localhost' -keyout /dev/stdout 2>/dev/null) ||
  { echo "openssl could not create a certificate" >&2; exit 1; }
export SAMPLE_TLS_PEM
# Plotgres always checks the certificate of the SMTP server, so it has to know this one.
E2E_CA_DIR=$(mktemp -d "${TMPDIR:-/tmp}/$project.XXXXXX")
export E2E_CA_DIR
openssl x509 -out "$E2E_CA_DIR/ca.pem" <<<"$SAMPLE_TLS_PEM"
chmod -R a+rX "$E2E_CA_DIR"
saml_keys=$(scripts/saml-keys.sh)
eval "$saml_keys"

if [[ -z ${E2E_IMAGE:-} ]]; then compose build server; fi
compose up --detach --wait --no-build --quiet-pull || fail "The containers did not start:"

# The token is logged shortly before the server is ready to use it.
for _ in $(seq 240); do
  token=$(compose logs --no-log-prefix server | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p')
  if [[ -n $token ]]; then break; fi
  sleep 0.25
done
if [[ -z $token ]]; then fail "The server did not log a setup token:" server; fi
# Also tries again after 503, the answer while it is starting.
curl --silent --fail --output /dev/null --max-time 5 --retry 60 --retry-delay 1 --retry-connrefused \
  "http://localhost:$E2E_PORT/readyz" || fail "The server did not become ready:" server

if [[ ${E2E_DEV:-} == 1 ]]; then
  if curl --silent --output /dev/null "$E2E_URL"; then
    echo "Something else already answers at $E2E_URL" >&2
    exit 1
  fi
  (cd web && PLOTGRES_DEV_PORT=$E2E_PORT PLOTGRES_DEV_WEB_PORT=$E2E_WEB_PORT exec node_modules/.bin/vite) &
  vite=$!
  curl --silent --output /dev/null --retry 60 --retry-delay 1 --retry-connrefused "$E2E_URL"
  kill -0 "$vite"
fi

if (($# > 0)); then
  # The tests complete the setup themselves, because it is one of the screens they test.
  SETUP_TOKEN=$token "$@"
else
  SETUP_TOKEN=$token node e2e/provision.ts || fail "The accounts were not created. The end of the server log:" server
  echo "Press Ctrl-C to stop and remove everything. The server log follows."
  # In the background, because bash handles signals only while it waits.
  compose logs --follow --tail 0 --no-log-prefix server &
  wait $!
  echo "The server stopped." >&2
  exit 1
fi
