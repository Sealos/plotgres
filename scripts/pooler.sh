#!/bin/sh
# Starts PgBouncer in transaction mode in front of a PostgreSQL, for the tests that go through a pooler.
#
#   scripts/pooler.sh NAME NETWORK TARGET USER [PORT]
#
# TARGET is the host and port of PostgreSQL in the Docker network NETWORK, and USER a superuser whose password is
# the same as its name. PORT is one of this computer, for a network that needs it.
set -eu
name=$1 network=$2 target=$3 user=$4 port=${5:-}

# The same version and content every time. Docker fetches it once, before the wait below begins.
image=ghcr.io/cloudnative-pg/pgbouncer:1.26.1@sha256:9f648625e11f67f5171f1edd31648c7d02a1a4a5e1b8adf7d4a9db30dce8c22b
# The registry sometimes refuses a request because there are too many at that moment.
pulls=0
until docker image inspect "$image" >/dev/null 2>&1 || docker pull --quiet "$image" >/dev/null; do
	pulls=$((pulls + 1))
	[ "$pulls" -lt 4 ] || exit 1
	sleep $((pulls * 5))
done

docker rm --force "$name" >/dev/null 2>&1 || true
# It asks PostgreSQL for the password of each role, so it knows those that the tests make. The pool is small, so that
# people get the sessions of each other.
docker run --detach --name "$name" --network "$network" ${port:+--publish "127.0.0.1:$port:6432"} \
	--env HOST="${target%:*}" --env PORT="${target##*:}" --env NAME="$user" --entrypoint sh "$image" -euc '
		mkdir -p /tmp/pooler
		printf "\"%s\" \"%s\"\n" "$NAME" "$NAME" >/tmp/pooler/users.txt
		cat >/tmp/pooler/pooler.ini <<-INI
			[databases]
			* = host=$HOST port=$PORT
			[pgbouncer]
			listen_addr = *
			listen_port = 6432
			unix_socket_dir =
			pool_mode = transaction
			auth_type = scram-sha-256
			auth_file = /tmp/pooler/users.txt
			auth_user = $NAME
			auth_dbname = postgres
			default_pool_size = 2
			server_idle_timeout = 5
			max_client_conn = 500
		INI
		exec pgbouncer /tmp/pooler/pooler.ini' >/dev/null

tries=0
until docker logs "$name" 2>&1 | grep -q "process up"; do
	tries=$((tries + 1))
	if [ "$tries" -gt 60 ]; then
		docker logs "$name"
		exit 1
	fi
	sleep 1
done
