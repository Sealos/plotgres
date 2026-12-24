#!/bin/sh
# Starts PgBouncer in transaction mode in front of a PostgreSQL, for the tests that go through a pooler.
#
#   scripts/pooler.sh NAME NETWORK TARGET USER [PORT]
#
# TARGET is the host and port of PostgreSQL in the Docker network NETWORK, and USER a superuser whose password is
# the same as its name. PORT is one of this computer, for a network that needs it.
set -eu
name=$1 network=$2 target=$3 user=$4 port=${5:-}

docker rm --force "$name" >/dev/null 2>&1 || true
# It asks PostgreSQL for the password of each role, so it knows those that the tests make. The pool is small, so that
# people get the sessions of each other.
docker run --detach --name "$name" --network "$network" ${port:+--publish "127.0.0.1:$port:6432"} \
	--env HOST="${target%:*}" --env PORT="${target##*:}" --env NAME="$user" alpine:3 sh -euc '
		apk add --quiet --no-progress pgbouncer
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
		exec su -s /bin/sh nobody -c "exec pgbouncer /tmp/pooler/pooler.ini"' >/dev/null

tries=0
until docker exec "$name" nc -z 127.0.0.1 6432 2>/dev/null; do
	tries=$((tries + 1))
	if [ "$tries" -gt 60 ]; then
		docker logs "$name"
		exit 1
	fi
	sleep 1
done
