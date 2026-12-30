#!/usr/bin/env bash
# Takes the pictures of the website and the guides from a real Plotgres: starts an image as docs/installation.md says,
# adds the example of docs/getting-started.md, the data of a guide and the shop of the demo, takes the pictures into docs/images, and
# removes everything.
# website/scripts/images.ts says what is on them.
#
# usage: scripts/website-images.sh IMAGE
#
# It needs Google Chrome, or another Chromium in CHROME.
set -euo pipefail
cd "$(dirname "$0")/.."

image=${1:?usage: scripts/website-images.sh IMAGE}
port=${SITE_IMAGES_PORT:-8092}
folder=$(mktemp -d "${TMPDIR:-/tmp}/plotgres-images.XXXXXX")
export COMPOSE_PROJECT_NAME=${DOCKER_PREFIX:-plotgres-dev}_images
export COMPOSE_FILE=$folder/compose.yaml:$folder/override.yaml
POSTGRES_PASSWORD=$(openssl rand -hex 24)
PLOTGRES_ENCRYPTION_KEY=$(openssl rand -base64 32)
export POSTGRES_PASSWORD PLOTGRES_ENCRYPTION_KEY

if [[ -n $(docker container ls --all --quiet --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME") ]]; then
  echo "$COMPOSE_PROJECT_NAME already exists. Remove it with: docker compose --project-name $COMPOSE_PROJECT_NAME down --volumes" >&2
  rm -r "$folder"
  exit 1
fi
cleanup() {
  trap '' INT TERM HUP
  docker compose --progress quiet down --volumes --timeout 5 || true
  rm -r "$folder"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

# The first code block of a document that starts with this text.
example() {
  awk -v start="$2" '
    inside && $0 == "```" { exit }
    inside { print; next }
    fence { fence = 0; if (index($0, start) == 1) { inside = 1; print; next } }
    /^```[a-z]/ { fence = 1 }' "docs/$1" | grep . || { echo "docs/$1 has no example that starts with \"$2\"" >&2; return 1; }
}

example installation.md 'services:' >"$folder/compose.yaml"
cat >"$folder/override.yaml" <<END
services:
  plotgres:
    image: $image
    environment:
      PLOTGRES_PUBLIC_URL: "http://localhost:$port"
      # Nothing can be sent there. With it, forms offer email.
      PLOTGRES_SMTP_HOST: smtp.example.com
      PLOTGRES_SMTP_FROM: plotgres@example.com
    ports: !override ["127.0.0.1:$port:8080"]
END

# Registries sometimes refuse a request for a moment.
for attempt in 1 2 3; do
  if docker compose --progress quiet up --detach --wait; then break; fi
  if ((attempt == 3)); then docker compose logs --tail 50 >&2; exit 1; fi
  sleep $((attempt * 10))
done
# The file that the document downloads, from this copy.
docker compose exec -T postgres psql -U plotgres --quiet --set ON_ERROR_STOP=1 <docs/examples/shop.sql
# The shop of the demo, for the examples of charts. The role is there already.
{
  echo 'CREATE DATABASE demo_shop;'
  echo '\connect demo_shop'
  sed '/^CREATE ROLE /d' web/demo/src/shop.sql
} | docker compose exec -T postgres psql -U plotgres --quiet --set ON_ERROR_STOP=1 >/dev/null
# The data of a guide, in a database of its own.
{
  echo 'CREATE DATABASE customers;'
  echo '\connect customers'
  example guides/retention-cohorts.md 'CREATE TABLE purchases'
  echo 'GRANT SELECT ON purchases TO plotgres_reader;'
} | docker compose exec -T postgres psql -U plotgres --quiet --set ON_ERROR_STOP=1

token=$(docker compose logs --no-log-prefix plotgres | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p' | tail -1)
(cd website && SETUP_TOKEN=$token node scripts/images.ts "http://localhost:$port") || {
  echo "What the server did not like:" >&2
  docker compose logs --no-log-prefix plotgres | grep -vE '"level":"INFO"|setup_token' >&2 || true
  exit 1
}
