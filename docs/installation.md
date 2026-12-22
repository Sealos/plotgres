# Installation

Plotgres is one container. It needs one PostgreSQL database, version 14 or later, where it keeps its own data: users, sessions and settings. Nothing else has to be installed.

> **Early development.** There is no release yet. The image `ghcr.io/sealos/plotgres:edge` is built from the newest commit. It can break, and a new version can need an empty database. Use it to try Plotgres, not for work that matters.
>
> Today you can install the server, create users and sign in through the HTTP API. The web page shows only the status of the server. Connecting a database, queries, charts and dashboards are not in the image yet. See the [roadmap](roadmap.md).

You need Docker with Compose, and `openssl` to create the secrets. The images are for amd64 and arm64.

## With a new PostgreSQL

This starts Plotgres and a PostgreSQL that only Plotgres can reach. Use an empty folder.

Create the secrets. The command does nothing if the file already exists, because a new key would make stored passwords unreadable:

```sh
test -e .env || (umask 077 && cat > .env <<END
POSTGRES_PASSWORD=$(openssl rand -hex 24)
PLOTGRES_ENCRYPTION_KEY=$(openssl rand -base64 32)
END
)
```

Save this as `compose.yaml`:

```yaml
services:
  plotgres:
    image: ghcr.io/sealos/plotgres:edge
    environment:
      DATABASE_URL: postgres://plotgres:${POSTGRES_PASSWORD}@postgres:5432/plotgres?sslmode=disable
      PLOTGRES_ENCRYPTION_KEY: ${PLOTGRES_ENCRYPTION_KEY}
      PLOTGRES_PUBLIC_URL: http://localhost:8080
    ports: ["127.0.0.1:8080:8080"]
    depends_on:
      postgres: { condition: service_healthy }
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    restart: unless-stopped

  postgres:
    image: postgres:18-alpine
    environment:
      POSTGRES_USER: plotgres
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes: ["postgres:/var/lib/postgresql"]
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "plotgres"]
      interval: 2s
      retries: 60
    restart: unless-stopped

volumes:
  postgres:
```

Start it:

```sh
docker compose up --detach --wait
```

Open <http://localhost:8080>. The page says "Ready" when the server can reach its database. Then [create the administrator](#create-the-administrator).

Only your own machine can open this address. To let other people use it, put it [behind a reverse proxy](reverse-proxy.md) with HTTPS.

## With a PostgreSQL you already have

Plotgres can use a database on a server that you already run. Create a role and a database for it, as an administrator of that server. Choose your own password:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE DATABASE plotgres OWNER plotgres;
```

It can also share a database with another application. Plotgres then keeps its tables in a schema of their own, called `plotgres`. Create it for the role, instead of a new database:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE SCHEMA plotgres AUTHORIZATION plotgres;
```

Write the settings to a file. Replace the user, the password, the host and the database in the first line:

```sh
(umask 077 && cat > plotgres.env <<END
DATABASE_URL=postgres://plotgres:change-me@db.example.com:5432/plotgres?sslmode=verify-full
PLOTGRES_ENCRYPTION_KEY=$(openssl rand -base64 32)
PLOTGRES_PUBLIC_URL=http://localhost:8080
END
)
```

Then start Plotgres:

```sh
docker run --detach --name plotgres --restart unless-stopped \
  --env-file plotgres.env --publish 127.0.0.1:8080:8080 \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  ghcr.io/sealos/plotgres:edge
```

- `sslmode=verify-full` encrypts the connection and checks the certificate of the server. Use `sslmode=disable` only on a network that you trust, such as a private Docker network. See [the database address](configuration.md#the-database-address).
- Inside a container, `localhost` is the container itself. If PostgreSQL runs on the same machine, use the host `host.docker.internal`. On Linux, also add `--add-host host.docker.internal:host-gateway` to the command, and let PostgreSQL accept connections from Docker's network.

## Create the administrator

While there is no user, each start writes a one-time token to the log. It stops a stranger who finds your new server from taking it. Print it:

```sh
docker compose logs plotgres | grep setup_token
```

If you used `docker run`, the command is `docker logs plotgres 2>&1 | grep setup_token`.

There is no page for this step yet, so send the token to the API. Replace the values. The password needs at least 12 characters:

```sh
curl http://localhost:8080/api/setup \
  --header 'Content-Type: application/json' \
  --data '{"token": "...", "email": "ada@example.com", "name": "Ada", "password": "..."}'
```

The answer contains the new administrator. The token cannot be used again.

To check the account, sign in and ask who you are:

```sh
curl --cookie-jar cookies http://localhost:8080/api/session \
  --header 'Content-Type: application/json' \
  --data '{"email": "ada@example.com", "password": "..."}'
curl --cookie cookies http://localhost:8080/api/account
```

The file `cookies` now holds a valid session. Delete it when you are done.

## Check that it works

| Address | Answers 200 when |
|---|---|
| `/healthz` | the server runs |
| `/readyz` | the server runs and its database answers |

The image has its own health check, which `docker ps` shows. If Plotgres does not start, the log says why. It lists every setting that is wrong, and never prints a secret.

## Update

```sh
docker compose pull && docker compose up --detach --wait
```

Plotgres updates its tables when it starts. There is no way back to an older version except restoring a backup, so make one first:

```sh
docker compose exec -T postgres pg_dump -U plotgres plotgres > plotgres.sql
```

Keep the encryption key too: it is [not part of this backup](security.md#the-encryption-key).

## Remove

```sh
docker compose down
```

This keeps the data in a Docker volume. Add `--volumes` to delete it as well. That cannot be undone.

## Kubernetes

A Helm chart is in preparation: see [issue #58](https://github.com/Sealos/plotgres/issues/58).
