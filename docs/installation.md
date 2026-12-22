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
      DATABASE_URL: postgres://plotgres:${POSTGRES_PASSWORD:?}@postgres:5432/plotgres?sslmode=disable
      PLOTGRES_ENCRYPTION_KEY: ${PLOTGRES_ENCRYPTION_KEY:?}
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
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?}
    volumes: ["postgres:/var/lib/postgresql"]
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "plotgres"]
      interval: 2s
      retries: 60
    restart: unless-stopped

volumes:
  postgres:
```

If Compose says later that a required variable is missing, `.env` was there before, or is incomplete. Look into it.

Start it:

```sh
docker compose up --detach --wait
```

Open <http://localhost:8080>. The page says "Ready" when the server can reach its database. Then [create the administrator](#create-the-administrator).

Only your own machine can open this address. To let other people use it, put it [behind a reverse proxy](reverse-proxy.md) with HTTPS.

## With a PostgreSQL you already have

Plotgres can use a database on a server that you already run. Create a role and a database for it, as an administrator of that server. Replace the password, for example with one from `openssl rand -hex 24`:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE DATABASE plotgres OWNER plotgres;
```

It can also share a database with another application. Plotgres then keeps its tables in a schema of their own, called `plotgres`. Connect to that database and create the schema, instead of a new database:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE SCHEMA plotgres AUTHORIZATION plotgres;
```

Create a file for the settings. Run this command as it is. It does nothing if the file already exists, because a new key would make stored passwords unreadable:

```sh
test -e plotgres.env || (umask 077 && key=$(openssl rand -base64 32) &&
  { echo "PLOTGRES_ENCRYPTION_KEY=$key"; cat; } > plotgres.env <<'END'
DATABASE_URL=postgres://plotgres:change-me@db.example.com:5432/plotgres?sslmode=verify-full
PLOTGRES_PUBLIC_URL=http://localhost:8080
END
)
```

Now open `plotgres.env` in an editor. In the line `DATABASE_URL`, replace the user, the password, the host and the database. If the password has anything other than letters and digits, [encode it first](configuration.md#the-database-address). Do not put quotes around the values.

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
docker compose logs plotgres | grep setup_token | tail -n 1
```

If you used `docker run`, the command is `docker logs plotgres 2>&1 | grep setup_token | tail -n 1`. If nothing appears, there is already a user.

There is no page for this step yet, so send the token to the API. Replace the values. The password needs at least 12 characters. If it contains `"` or `\`, write a `\` before each of them:

```sh
curl http://localhost:8080/api/setup --header 'Content-Type: application/json' --data @- <<'END'
{"token": "...", "email": "ada@example.com", "name": "Ada", "password": "..."}
END
```

The answer contains the new administrator. The token cannot be used again.

To check the account, sign in and ask who you are:

```sh
(umask 077 && curl --cookie-jar plotgres-cookies http://localhost:8080/api/session \
  --header 'Content-Type: application/json' --data @- <<'END'
{"email": "ada@example.com", "password": "..."}
END
)
curl --cookie plotgres-cookies http://localhost:8080/api/account
```

The file `plotgres-cookies` now holds a valid session. Delete it when you are done. Your shell may keep the password in its history, so delete it there too.

## Check that it works

| Address | Answers 200 when |
|---|---|
| `/healthz` | the server runs |
| `/readyz` | the server runs and its database answers |

The image has its own health check, which `docker ps` shows. If Plotgres does not start, the log says why. It lists every setting that is wrong, and never prints a secret.

## Back up

A backup has everything that Plotgres stores, except the encryption key. It contains the hashes of passwords, so nobody else may read it. The commands below write to the folder `plotgres-backups` in your home folder. Each backup is a new file that only you can read. It gets its final name only when it is complete, so a failure never replaces an earlier backup. You can run them while Plotgres is in use.

If you installed Plotgres with Compose, run this in the folder of `compose.yaml`:

```sh
(
  umask 077
  file=~/plotgres-backups/plotgres-$(date +%Y-%m-%dT%H%M%S).sql
  mkdir -p ~/plotgres-backups &&
    docker compose exec -T postgres pg_dump -U plotgres --schema=plotgres plotgres > "$file.part" &&
    tail -n 5 "$file.part" | grep -q 'database dump complete' &&
    mv "$file.part" "$file" && echo "The backup is $file" ||
    { echo 'THE BACKUP FAILED. Do not update.'; false; }
)
```

If you used `docker run`, run this in the folder of `plotgres.env`:

```sh
(
  umask 077
  file=~/plotgres-backups/plotgres-$(date +%Y-%m-%dT%H%M%S).sql
  mkdir -p ~/plotgres-backups &&
    docker run --rm --env-file plotgres.env --env PGSSLROOTCERT=system postgres:18-alpine \
      sh -c 'exec pg_dump --schema=plotgres "$DATABASE_URL"' > "$file.part" &&
    tail -n 5 "$file.part" | grep -q 'database dump complete' &&
    mv "$file.part" "$file" && echo "The backup is $file" ||
    { echo 'THE BACKUP FAILED. Do not update.'; false; }
)
```

- `PGSSLROOTCERT=system` lets `pg_dump` check the certificate with the public authorities, as Plotgres does. Leave out `--env PGSSLROOTCERT=system` if your address has another `sslmode` than `verify-full`, or an `sslrootcert`. For a private authority, mount its certificate as you do for Plotgres.
- If you started Plotgres with `--network` or `--add-host`, add the same option here.
- The version of the `postgres` image must not be older than your server.

A file that ends in `.part` is what a failed backup left. Delete it.

Copy the backups to another machine. Keep a copy of the encryption key too, but [in another place](security.md#the-encryption-key).

## Update

Plotgres updates its tables when it starts. The only way back to an older version is to restore a backup, so do this in order.

**1. Note the version that runs now.** With Compose:

```sh
docker image inspect --format '{{index .RepoDigests 0}}' \
  "$(docker inspect --format '{{.Image}}' "$(docker compose ps --all --quiet plotgres)")"
```

With `docker run`:

```sh
docker image inspect --format '{{index .RepoDigests 0}}' "$(docker inspect --format '{{.Image}}' plotgres)"
```

Keep the answer with the backup. It starts with `ghcr.io/sealos/plotgres@sha256:` and always means this exact version, while `edge` moves.

**2. [Make a backup](#back-up).** Go on only if it says "The backup is", and the name of the file.

**3. Update.** With Compose:

```sh
docker compose pull && docker compose up --detach --wait
```

With `docker run`, get the new image and remove the old container, which holds no data. Then run the same `docker run` command as [when you installed it](#with-a-postgresql-you-already-have):

```sh
docker pull ghcr.io/sealos/plotgres:edge && docker rm --force plotgres
```

## Restore a backup

This replaces everything in Plotgres with the state of the backup: users, passwords and sessions too. Someone whom you deactivated since then is active again.

The commands do not delete the present data. They rename its schema to `plotgres_before_restore`. If anything fails, the database stays as it was.

- **To go back to an older version**, first replace `ghcr.io/sealos/plotgres:edge` in `compose.yaml` or in the `docker run` command with the version that you noted. An older version does not start with the tables of a newer one.
- **On a new machine**, first [install Plotgres](#with-a-new-postgresql) with the encryption key from the old one, and start it once.

With Compose, replace the name of the file:

```sh
docker compose stop plotgres &&
  docker compose exec -T postgres psql -U plotgres --no-psqlrc --quiet --single-transaction --set ON_ERROR_STOP=1 \
    --command 'ALTER SCHEMA plotgres RENAME TO plotgres_before_restore' --file - \
    < ~/plotgres-backups/plotgres-2026-01-31T120000.sql &&
  docker compose up --detach --wait
```

With `docker run`, the same notes apply as for the backup. If Plotgres shares the database with another application, its role may not create a schema. Then an administrator must run `GRANT CREATE ON DATABASE shop TO plotgres` before, with the name of your database, and can revoke it afterwards:

```sh
docker stop plotgres &&
  docker run --rm --interactive --env-file plotgres.env --env PGSSLROOTCERT=system postgres:18-alpine \
    sh -c 'exec psql "$DATABASE_URL" --no-psqlrc --quiet --single-transaction --set ON_ERROR_STOP=1 \
      --command "ALTER SCHEMA plotgres RENAME TO plotgres_before_restore" --file -' \
    < ~/plotgres-backups/plotgres-2026-01-31T120000.sql &&
  docker rm plotgres
```

Then run your `docker run` command again.

If a command fails, Plotgres stays stopped. Read the error, and start it again with `docker compose up --detach` or `docker start plotgres`. If the error says that `plotgres_before_restore` already exists, it is left from an earlier restore.

Sign in and check that everything is there. Only then delete the renamed data. This cannot be undone:

```sql
DROP SCHEMA plotgres_before_restore CASCADE;
```

With Compose, `docker compose exec postgres psql -U plotgres` opens a prompt where you can run it.

## Remove

With Compose:

```sh
docker compose down
```

This keeps the data in a Docker volume. Add `--volumes` to delete it as well. That cannot be undone.

With `docker run`:

```sh
docker rm --force plotgres
```

This keeps the data in your PostgreSQL. To delete it as well, an administrator can run one of these. That cannot be undone:

- If Plotgres has a database of its own: `DROP DATABASE plotgres`, then `DROP ROLE plotgres`.
- If it shares a database: **never drop the database**. Connect to it and run `DROP SCHEMA plotgres CASCADE`, then `DROP ROLE plotgres`.

Keep the encryption key for as long as you keep a backup.

## Kubernetes

A Helm chart is in preparation: see [issue #58](https://github.com/Sealos/plotgres/issues/58).
