# Installation

Plotgres is one container. It needs one PostgreSQL database, version 14 or later, where it keeps its own data: users, connections, questions, dashboards and the results of scheduled questions. Nothing else has to be installed.

> **Plotgres is young.** The project reviewed its own code for security before version 0.2.0 and fixed what it found, but nobody outside has audited it. [Make backups](#back-up). The [roadmap](roadmap.md#what-is-missing) says what is missing.

The image `latest` is the newest [release](https://github.com/Sealos/plotgres/releases). It does not change on your machine until you [update](#update). To stay on one version, write its number instead, for example `0.1.0`.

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
    image: ghcr.io/sealos/plotgres:latest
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

Open <http://localhost:8080>. The page asks for a setup token. Now [create the administrator](#create-the-administrator).

Only your own machine can open this address. To let other people use it, put it [behind a reverse proxy](reverse-proxy.md) with HTTPS.

## With a PostgreSQL you already have

Plotgres can use a database on a server that you already run. Create a role and a database for it, as an administrator of that server. Replace the password, for example with one from `openssl rand -hex 24`:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE DATABASE plotgres OWNER plotgres;
```

It can also share a database with another application. Plotgres then keeps its tables in a schema of their own, called `plotgres` unless you [choose another name](configuration.md#the-schema). Connect to that database and create the schema, instead of a new database:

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
  ghcr.io/sealos/plotgres:latest
```

Then [create the administrator](#create-the-administrator).

- `sslmode=verify-full` encrypts the connection and checks the certificate of the server. Use `sslmode=disable` only on a network that you trust, such as a private Docker network. See [the database address](configuration.md#the-database-address).
- Inside a container, `localhost` is the container itself. If PostgreSQL runs on the same machine, see [a database on the same machine](configuration.md#a-database-on-the-same-machine).

## Create the administrator

While there is no user, each start writes a one-time token to the log. It stops a stranger who finds your new server from taking it. Print it:

```sh
docker compose logs plotgres | grep setup_token | tail -n 1
```

If you used `docker run`, the command is `docker logs plotgres 2>&1 | grep setup_token | tail -n 1`. If nothing appears, there is already a user.

The token is the text after `"setup_token":`, without the quotes. Each start makes a new one, so use the newest.

Open <http://localhost:8080> and enter the token, your name, your email and a password with at least 12 characters. Nothing is sent to the email, you only sign in with it. Then you are signed in, and the token cannot be used again.

[Getting started](getting-started.md) goes on from here: connect a database, ask a first question and make a dashboard.

## Check that it works

| Address | Answers 200 when |
|---|---|
| `/healthz` | the server runs |
| `/readyz` | the server runs and its database answers |

<http://localhost:8080/status> shows the same as a page, without signing in. The image has its own health check, which `docker ps` shows. If Plotgres does not start, the log says why. It lists every setting that is wrong, and never prints a secret.

## Back up

Everything that Plotgres stores is in one schema of its database, called `plotgres`. If you set [another name](configuration.md#the-schema), write it in everything that follows wherever `plotgres` is the name of a schema: after `--schema`, `ALTER SCHEMA`, `RENAME TO` and `DROP SCHEMA`. This is also true for the start of `plotgres_before_restore` and `plotgres_bad_restore`: with the name `reports`, write `reports_before_restore` and `reports_bad_restore`. **Otherwise you can rename or delete the data of another Plotgres in the same database.** If your name has more than 48 bytes, shorten the start of these two, because PostgreSQL cuts names after 63. A name with capital letters, spaces or other special characters also needs double quotes, inside the single ones: `--schema '"My reports"'` and `'ALTER SCHEMA "My reports" RENAME TO "My reports_before_restore"'`. Only the encryption key is somewhere else. Keep a copy of the key too, but [in another place than the backups](security.md#the-encryption-key).

A backup contains the hashes of passwords, so nobody else may read it. Copy it to another machine. You can make one while Plotgres is in use.

### With Compose

Run this in the folder of `compose.yaml`. Each backup is a new file, in a folder that only you can open:

```sh
mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups
file=~/plotgres-backups/plotgres-$(date +%Y-%m-%d-%H%M%S).sql
docker compose exec -T postgres pg_dump -U plotgres --schema plotgres --no-owner --no-privileges plotgres > "$file"
```

Check that it is complete:

```sh
grep '^-- PostgreSQL database dump complete' "$file" && echo "$file"
```

This must print that line and the name of the file. If it prints nothing, the backup failed: delete the file.

### With your own PostgreSQL

If you already back up this database, that is enough. Restore it with the same tool, while Plotgres is stopped. The rest of this part is for you if you have no such backup, or want one of Plotgres alone.

Use `pg_dump` and `psql` in the same major version as your server, because a file from a newer one may not work on it. **For PostgreSQL 14 and 15, use version 16.** Older tools cannot check a certificate with the public authorities.

This opens a shell that has both. Replace `18` with your version:

```sh
mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups
docker run --rm --interactive --tty --user "$(id -u):$(id -g)" \
  --volume ~/plotgres-backups:/backups --workdir /backups \
  --env PGSSLMODE=verify-full --env PGSSLROOTCERT=system \
  postgres:18-alpine sh
```

If your `DATABASE_URL` has another `sslmode`, write that one, and leave out `PGSSLROOTCERT`. If you started Plotgres with `--network` or `--add-host`, add the same option here.

In this shell, make the backup. Replace the host, the role and the database. `pg_dump` asks for the password:

```sh
file=plotgres-$(date +%Y-%m-%d-%H%M%S).sql
pg_dump --host db.example.com --username plotgres --dbname plotgres \
  --schema plotgres --no-owner --no-privileges --file "$file"
```

Then check that it is complete:

```sh
grep '^-- PostgreSQL database dump complete' "$file" && echo "$file"
```

This must print that line and the name of the file, which is in `plotgres-backups` in your home folder. If it does not, the backup failed: delete the file. `exit` leaves the shell.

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

Keep the answer with the backup. It starts with `ghcr.io/sealos/plotgres@sha256:` and always means this exact version, while `latest` moves to each release.

**2. [Make a backup](#back-up)**, and check that it is complete.

**3. Update.** Read the [release notes](https://github.com/Sealos/plotgres/releases) first, and from 0.1.0 also [what changes](security.md#update-from-version-010). If your image has a number or `@sha256:` instead of `latest`, write the new version there, or nothing is updated. With `docker run`, do so in both commands.

If several instances share one PostgreSQL, stop all of them before you start **the version that adds folders, personal items and the archive**, or update with only one instance. An instance of the version before shows private items to everyone who may use the connection, shows what is in the archive, and deletes for good. The commands below stop the only instance first, so there is nothing more to do.

With Compose:

```sh
docker compose pull && docker compose up --detach --wait
```

With `docker run`, get the new image and remove the old container, which holds no data. Then run the same `docker run` command as [when you installed it](#with-a-postgresql-you-already-have):

```sh
docker pull ghcr.io/sealos/plotgres:latest && docker rm --force plotgres
```

## Restore a backup

This brings back the state of the backup: questions and dashboards, and users, passwords and sessions too. Someone whom you deactivated since then is active again.

A backup goes back into the schema that it came from. To restore it under another name, restore it first, then [rename the schema](configuration.md#rename-the-schema).

The present data is not deleted. Its schema gets the name `plotgres_before_restore`, or one that starts with [your own name of the schema](#back-up). If the restore fails, nothing in the database changes.

On a new machine, first [install Plotgres](#with-a-new-postgresql) with the encryption key from the old one, and start it once.

### With Compose

Choose the file, and check that it is complete. Go on only if this prints a line:

```sh
file=~/plotgres-backups/plotgres-2026-01-31-120000.sql
grep '^-- PostgreSQL database dump complete' "$file"
```

Stop Plotgres and restore:

```sh
docker compose stop plotgres &&
  docker compose exec -T postgres psql -U plotgres --quiet --single-transaction --set ON_ERROR_STOP=1 \
    --command 'ALTER SCHEMA plotgres RENAME TO plotgres_before_restore' --file - < "$file"
```

If this shows no error and you want to go back to an older version, now replace the image of Plotgres in `compose.yaml` with the version that you noted. If there was an error, change nothing. In both cases, start Plotgres again with `docker compose up --detach --wait`.

### With your own PostgreSQL

If Plotgres shares the database with another application, its role may not create a schema. An administrator must first allow it, with the names of your database and role: `GRANT CREATE ON DATABASE shop TO plotgres`.

Open [the shell with `psql`](#with-your-own-postgresql). Choose the file, and check that it is complete. Go on only if this prints a line:

```sh
file=plotgres-2026-01-31-120000.sql
grep '^-- PostgreSQL database dump complete' "$file"
```

In another terminal, stop Plotgres with `docker stop plotgres`. Then restore, in the shell with `psql`. Use the role from `DATABASE_URL`, because it becomes the owner of the tables:

```sh
psql --host db.example.com --username plotgres --dbname plotgres \
  --no-psqlrc --quiet --single-transaction --set ON_ERROR_STOP=1 \
  --command 'ALTER SCHEMA plotgres RENAME TO plotgres_before_restore' --file "$file"
```

If there was an error, start the old container again with `docker start plotgres`. If there was none, that is enough too, unless you want to go back to an older version. In that case remove the container with `docker rm plotgres`, and run your `docker run` command with the version that you noted as the image.

### Check it, then clean up

Sign in and check that everything is there. **Until then, never delete `plotgres_before_restore`.** It can be the only good copy of your data. You need `psql` for the rest. With Compose, `docker compose exec postgres psql -U plotgres` opens it.

If everything is there, delete the old data. This cannot be undone. With [another name of the schema](#back-up), write it at the start, because `plotgres_before_restore` can belong to another Plotgres:

```sql
DROP SCHEMA plotgres_before_restore CASCADE;
```

If something is wrong, or if a restore says that `plotgres_before_restore` already exists and you never checked the earlier one, go back to the data from before. Stop Plotgres, then rename both schemas. With another name of the schema, write it in all four places:

```sql
BEGIN;
ALTER SCHEMA plotgres RENAME TO plotgres_bad_restore;
ALTER SCHEMA plotgres_before_restore RENAME TO plotgres;
COMMIT;
```

Start Plotgres with the version that it had before the restore. You can then try again with another backup.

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

This keeps the data in your PostgreSQL. An administrator can delete it as well. That cannot be undone.

If Plotgres has a database of its own:

```sql
DROP DATABASE plotgres;
DROP ROLE plotgres;
```

If it shares a database, **do not drop the database**. Connect to it, and replace `shop` with its name, and `plotgres` after `DROP SCHEMA` and `IF EXISTS` with the name of the schema if you chose another, also at the start of the longer names. The others can belong to another Plotgres:

```sql
DROP SCHEMA IF EXISTS plotgres_before_restore CASCADE;
DROP SCHEMA IF EXISTS plotgres_bad_restore CASCADE;
DROP SCHEMA plotgres CASCADE;
REVOKE CREATE ON DATABASE shop FROM plotgres;
DROP ROLE plotgres;
```

If PostgreSQL then says that other objects depend on the role, look at them before you delete anything.

Keep the encryption key for as long as you keep a backup.

## Kubernetes

There is a Helm chart. See [Kubernetes](kubernetes.md). To install it with Terraform, see [Terraform](terraform.md).
