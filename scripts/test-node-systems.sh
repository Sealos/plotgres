#!/usr/bin/env bash
# Installs @plotgres/core in containers in the ways in which people do it, and in which it goes wrong, and looks whether
# the program or the WebAssembly runs. scripts/test-node.sh tests what the two do.
#
# usage: scripts/test-node-systems.sh FOLDER
#
# FOLDER is what scripts/build-packages.sh wrote, or has the files that npm packed from it. PLATFORM is that of the containers, such as linux/amd64, and without it
# that of this computer.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
packages=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
prefix="${DOCKER_PREFIX:-plotgres-dev}-systems"
work=$(mktemp -d)
failed=0

cleanup() {
	docker rm --force --volumes "$prefix-postgres" "$prefix-registry" "$prefix-app" >/dev/null 2>&1 || true
	docker volume rm "$prefix" >/dev/null 2>&1 || true
	docker network rm "$prefix" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT
cleanup
mkdir -p "$work/files"
if [[ -f $packages/order.txt ]]; then
	while read -r name; do
		if [[ $name == core || $name == *-* ]]; then npm pack --silent --pack-destination "$work/files" "$packages/$name" >/dev/null; fi
	done <"$packages/order.txt"
else
	cp "$packages"/*.tgz "$work/files/"
fi
chmod -R a+rX "$work"
version=$(tar -xzOf "$work"/files/plotgres-core-*.tgz package/package.json | node -p 'JSON.parse(fs.readFileSync(0, "utf8")).version')

docker network create "$prefix" >/dev/null
docker run --detach --name "$prefix-postgres" --network "$prefix" --env POSTGRES_PASSWORD=made-up postgres:18-alpine >/dev/null
docker run --detach --name "$prefix-registry" --network "$prefix" --volume "$work/files:/files:ro" --volume "$PWD/node/test:/test:ro" \
	node:24-alpine node /test/registry.ts /files 4873 >/dev/null
for _ in $(seq 240); do
	if docker exec "$prefix-postgres" pg_isready --quiet --host 127.0.0.1 --username postgres; then break; fi
	sleep 0.5
done

settings=(
	--network "$prefix" ${PLATFORM:+--platform "$PLATFORM"} --volume "$PWD/node/test/apps:/test:ro" --workdir /app
	--env "PLOTGRES_DATABASE_URL=postgres://postgres:made-up@$prefix-postgres:5432/postgres?sslmode=disable"
	--env "PLOTGRES_ENCRYPTION_KEY=$(openssl rand -base64 32)" --env PLOTGRES_PUBLIC_URL=http://localhost:3000
	--env COREPACK_ENABLE_DOWNLOAD_PROMPT=0 --env NODE_NO_WARNINGS=1
)
begin='echo "{\"type\":\"module\"}" >package.json; cp /test/start.js .; echo "@plotgres:registry=http://'$prefix'-registry:4873/" >.npmrc'
npm="$begin; npm install --silent --no-audit --no-fund @plotgres/core"

# try WANTED WHAT [OPTION...] IMAGE COMMAND: the last line of the command has to begin with WANTED, a pattern.
try() {
	local wanted=$1 what=$2 said
	shift 2
	local command=${*: -1}
	said=$(docker run --rm --name "$prefix-app" "${settings[@]}" "${@:1:$#-1}" sh -euc "$command" 2>&1) || true
	if [[ $(tail -n 1 <<<"$said") =~ ^$wanted ]]; then
		echo "ok    $what: $(tail -n 1 <<<"$said")"
	else
		printf 'FAIL  %s, which should be "%s":\n%s\n' "$what" "$wanted" "$said" >&2
		failed=1
	fi
}

try 'program 200' 'npm in Alpine' node:24-alpine "$npm; node start.js"
# It has neither certificates nor time zones.
try 'program 200' 'npm in Debian, slim' node:24-slim "$npm; node start.js"
try 'program 200' 'pnpm' node:24-alpine "$begin; corepack enable; corepack prepare pnpm@12.30.1 --activate; pnpm add --silent @plotgres/core; node start.js"
try 'program 200' "Yarn with Plug'n'Play" node:24-alpine "$begin; rm .npmrc; corepack enable
	printf 'enableTelemetry: false\nenableGlobalCache: false\nenableImmutableInstalls: false\nunsafeHttpWhitelist: [\"*\"]\nnpmScopes: {plotgres: {npmRegistryServer: \"http://$prefix-registry:4873\"}}\n' >.yarnrc.yml
	corepack use yarn@4.12.0 >/dev/null; yarn add @plotgres/core@$version >/dev/null; test -f .pnp.cjs; yarn node start.js"
try 'webassembly 200 the package @plotgres/linux-.* is not installed' 'without optional dependencies' node:24-alpine "$npm --omit=optional; node start.js"
try 'webassembly 200 the package @plotgres/linux-.* is not installed' 'node_modules of a Mac' node:24-alpine "$npm --os=darwin --cpu=arm64; ls node_modules/@plotgres | grep -q darwin-arm64; node start.js"
try 'error .*should run as a program, but the package' 'the same, if it has to be the program' --env PLOTGRES_RUN_AS=program node:24-alpine "$npm --omit=optional; node start.js || true"
try 'webassembly 200 .* cannot be started: .*EACCES' 'a file system from which nothing can be started' --tmpfs /app:noexec node:24-alpine "$npm; node start.js"
try 'webassembly 200 .* cannot be started: ' 'a program for another processor' node:24-alpine \
	"$npm; cd node_modules/@plotgres/linux-*; head -c 100000 /dev/urandom >plotgres; cd /app; node start.js"
try 'webassembly 200 .* cannot be started: ' 'Node may start no other program' node:24-alpine "$npm; node --permission --allow-fs-read='*' --allow-worker start.js"

docker volume create "$prefix" >/dev/null
try 'prepared' 'prepare' --volume "$prefix:/app" node:24-alpine "$npm; cp /test/stranger.js .; echo prepared"
try 'program 200' 'everything can only be read, without rights and without a folder for temporary files' \
	--volume "$prefix:/app:ro" --read-only --user 65534 --cap-drop ALL --security-opt no-new-privileges node:24-alpine 'node start.js'
# Root starts both, each as another user.
try 'nothing' 'another user finds no way in' --volume "$prefix:/app:ro" --env WAIT=true node:24-slim '
	setpriv --reuid 1001 --regid 1001 --clear-groups node start.js >/tmp/said & sleep 1
	for _ in $(seq 60); do if grep -q 200 /tmp/said; then break; fi; sleep 0.5; done
	read -r way status pid </tmp/said; test "$way" = program
	setpriv --reuid 1002 --regid 1002 --clear-groups node stranger.js "$pid"'
exit "$failed"
