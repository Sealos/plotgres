# Installation

<!--
title: Install Plotgres with Docker or as a single binary
description: Install Plotgres with Docker Compose or as a single binary on Linux and macOS, use your own PostgreSQL, and back up, update and remove it.
-->

Plotgres runs as one container, or as [a single binary without Docker](#without-docker). You can also run it [inside a Node.js application](node.md). It needs a PostgreSQL database, version 14 or later, for its own data: users, connections, questions, dashboards and the results of scheduled questions. There is nothing else to install.

If you're still deciding, [Is it for you?](who-it-is-for.md) covers who Plotgres is for and what is missing. Once it's running, [set up backups](#back-up).

The examples use the image tag `latest`, which is the newest [release](https://github.com/Sealos/plotgres/releases). Your installation stays on the version it has until you [update](#update). To pin a version, use its number as the tag, for example `0.7.0`. <!-- x-release-please-version -->

For Docker, you need Compose, and `openssl` to generate the secrets. There are images for amd64 and arm64.

## With a new PostgreSQL

This starts Plotgres and a PostgreSQL container that only Plotgres can reach. Work in an empty folder.

Generate the secrets first. If `.env` already exists, the command leaves it alone, because a new encryption key would make stored passwords unreadable:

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
      PLOTGRES_DATABASE_URL: postgres://plotgres:${POSTGRES_PASSWORD:?}@postgres:5432/plotgres?sslmode=disable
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

Start both:

```sh
docker compose up --detach --wait
```

If Compose complains about a missing variable, you already had a `.env` file without it. Check what is in it.

Open <http://localhost:8080>. The page asks for a setup token, which you need to [create the administrator](#create-the-administrator).

This address only works on your own machine. To give other people access, put Plotgres [behind a reverse proxy](reverse-proxy.md) with HTTPS.

## With a PostgreSQL you already have

As an administrator of your PostgreSQL server, create a role and a database for Plotgres. Replace the password, for example with one from `openssl rand -hex 24`:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE DATABASE plotgres OWNER plotgres;
```

Plotgres can also share a database with another application. It keeps its tables in a separate schema, called `plotgres` unless you [choose another name](configuration.md#the-schema). In that case, connect to the existing database and create the schema instead of a new database:

```sql
CREATE ROLE plotgres LOGIN PASSWORD 'change-me';
CREATE SCHEMA plotgres AUTHORIZATION plotgres;
```

Next, create the settings file. Run this command unchanged; you edit the file afterwards. If the file already exists, the command leaves it alone, because a new encryption key would make stored passwords unreadable:

```sh
test -e plotgres.env || (umask 077 && key=$(openssl rand -base64 32) &&
  { echo "PLOTGRES_ENCRYPTION_KEY=$key"; cat; } > plotgres.env <<'END'
PLOTGRES_DATABASE_URL=postgres://plotgres:change-me@db.example.com:5432/plotgres?sslmode=verify-full
PLOTGRES_PUBLIC_URL=http://localhost:8080
END
)
```

Open `plotgres.env` in an editor and put your own user, password, host and database into `PLOTGRES_DATABASE_URL`. If the password contains anything other than letters and digits, [encode it first](configuration.md#the-database-address). Don't put quotes around the values.

`sslmode=verify-full` encrypts the connection and checks the server's certificate. Use `sslmode=disable` only on a network you trust, such as a private Docker network. The other options are described under [the database address](configuration.md#the-database-address).

Inside a container, `localhost` is the container itself. If PostgreSQL runs on the same machine as Docker, see [a database on the same machine](configuration.md#a-database-on-the-same-machine).

Start Plotgres:

```sh
docker run --detach --name plotgres --restart unless-stopped \
  --env-file plotgres.env --publish 127.0.0.1:8080:8080 \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  ghcr.io/sealos/plotgres:latest
```

Then [create the administrator](#create-the-administrator).

## Create the administrator

Until the first user exists, Plotgres writes a one-time setup token to its log each time it starts. Without the token, nobody else who finds your new server can claim it. Print it:

```sh
docker compose logs plotgres | grep setup_token | tail -n 1
```

With `docker run`, use `docker logs plotgres 2>&1 | grep setup_token | tail -n 1`. [Without Docker](#install-the-service), the log is in the journal. If nothing is printed, a user already exists.

The token is the text after `"setup_token":`, without the quotes. Each start replaces it, so use the newest one.

Open <http://localhost:8080> and enter the token, your name, your email and a password of at least 12 characters. You'll sign in with the email address, and the setup sends nothing to it. You're then signed in, and the token no longer works.

Continue with [Getting started](getting-started.md) to connect a database, create a question and build a dashboard.

## Check that it works

| Path | Returns 200 when |
|---|---|
| `/healthz` | the server is running |
| `/readyz` | the server is running and can reach its own database |

<http://localhost:8080/status> shows the same on a page that anyone can open without signing in. The image also has a health check, and `docker ps` shows its result.

If Plotgres doesn't start, look at the log. It lists every setting that is wrong, and never prints a secret.

## Back up

Everything Plotgres stores is in one schema of its database, called `plotgres`. Only the encryption key is elsewhere, in your settings. Keep a copy of it too, [in a different place from the backups](security.md#the-encryption-key).

You can make a backup while Plotgres is in use. Copy it to another machine, and keep it private, because it contains password hashes.

If you changed the name of the schema, read [With another schema name](#with-another-schema-name) before you run any of the commands for backing up, restoring or removing.

### With Compose

Run this in the folder that contains `compose.yaml`. It writes each backup to a new file, in a folder that only you can open:

```sh
mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups
file=~/plotgres-backups/plotgres-$(date +%Y-%m-%d-%H%M%S).sql
docker compose exec -T postgres pg_dump -U plotgres --schema plotgres --no-owner --no-privileges plotgres > "$file"
```

Check that the backup is complete:

```sh
grep '^-- PostgreSQL database dump complete' "$file" && echo "$file"
```

This must print that line and the name of the file. If it prints nothing, the backup failed, so delete the file.

### With your own PostgreSQL

If you already back up the whole database, you don't need a separate backup for Plotgres. To restore it, stop Plotgres and use the same tool. Otherwise, or if you want a backup of Plotgres alone, use `pg_dump` as described here.

Use the same major version of `pg_dump` and `psql` as your server, because a backup made with newer tools may not restore on it. The exception is PostgreSQL 14 and 15: use version 16 of the tools there, because older ones can't check a certificate against the public certificate authorities.

This opens a shell with both tools. Replace `18` with your version:

```sh
mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups
docker run --rm --interactive --tty --user "$(id -u):$(id -g)" \
  --volume ~/plotgres-backups:/backups --workdir /backups \
  --env PGSSLMODE=verify-full --env PGSSLROOTCERT=system \
  postgres:18-alpine sh
```

If your `PLOTGRES_DATABASE_URL` has a different `sslmode`, use that one and leave out `PGSSLROOTCERT`. If you started Plotgres with `--network` or `--add-host`, add the same option here.

Make the backup in this shell, with your own host, role and database. `pg_dump` asks for the password:

```sh
file=plotgres-$(date +%Y-%m-%d-%H%M%S).sql
pg_dump --host db.example.com --username plotgres --dbname plotgres \
  --schema plotgres --no-owner --no-privileges --file "$file"
```

Check that the backup is complete:

```sh
grep '^-- PostgreSQL database dump complete' "$file" && echo "$file"
```

This must print that line and the name of the file, which is in `plotgres-backups` in your home folder. If it prints nothing, the backup failed, so delete the file. Leave the shell with `exit`.

### With another schema name

If you set [another name for the schema](configuration.md#the-schema), use it in all commands for backing up, restoring and removing, wherever `plotgres` is the name of a schema: after `--schema`, `ALTER SCHEMA`, `RENAME TO`, `DROP SCHEMA` and `IF EXISTS`. The names `plotgres_before_restore` and `plotgres_bad_restore` change too. For a schema called `reports`, they become `reports_before_restore` and `reports_bad_restore`.

**If you miss one, you can rename or delete the data of another Plotgres installation in the same database.**

PostgreSQL cuts names off after 63 bytes. If yours is longer than 48 bytes, use a shortened form of it in front of `_before_restore` and `_bad_restore`.

A name with capital letters, spaces or other special characters needs double quotes inside the single ones: `--schema '"My reports"'` and `'ALTER SCHEMA "My reports" RENAME TO "My reports_before_restore"'`.

## Update

Plotgres updates its tables when it starts, and the only way back to an older version is to restore a backup. If you run the binary without Docker, follow [Update the program](#update-the-program) instead.

First, note the version you're running now. With Compose:

```sh
docker image inspect --format '{{index .RepoDigests 0}}' \
  "$(docker inspect --format '{{.Image}}' "$(docker compose ps --all --quiet plotgres)")"
```

With `docker run`:

```sh
docker image inspect --format '{{index .RepoDigests 0}}' "$(docker inspect --format '{{.Image}}' plotgres)"
```

Keep the output with your backup. It starts with `ghcr.io/sealos/plotgres@sha256:` and always refers to this exact version, while `latest` moves with each release.

Then [make a backup](#back-up) and check that it is complete.

Read the [release notes](https://github.com/Sealos/plotgres/releases) before you update. If you're updating from 0.1.0, also read [what changes](security.md#update-from-version-010). If you pinned the image to a version number or `@sha256:` instead of `latest`, change it to the new version, or nothing is updated. With `docker run`, change it in both the `docker pull` and the `docker run` command.

If several instances share one PostgreSQL, stop all of them before you start the new version, or scale down to one instance for the update. An older instance running alongside a new one can show wrong results, lose settings that people save, show things that should be hidden, or skip a newer check at sign-in. With a single instance, the commands below already stop it first.

With Compose:

```sh
docker compose pull && docker compose up --detach --wait
```

With `docker run`, pull the new image and remove the old container, which holds no data. Then run the same `docker run` command as [when you installed it](#with-a-postgresql-you-already-have):

```sh
docker pull ghcr.io/sealos/plotgres:latest && docker rm --force plotgres
```

## Restore a backup

Restoring brings back everything as it was at the time of the backup: questions and dashboards, but also users, passwords and sessions. Anyone you have deactivated since then is active again.

Your current data is kept. Its schema is renamed to `plotgres_before_restore`, and if the restore fails, nothing in the database changes.

The backup goes back into the schema it came from. If that isn't called `plotgres`, [adapt the commands](#with-another-schema-name). To move the data to a schema with a different name, restore it first and then [rename the schema](configuration.md#rename-the-schema).

On a new machine, first [install Plotgres](#with-a-new-postgresql) with the encryption key of the old installation, and start it once.

### With Compose

Choose the file and check that it is complete. Continue only if this prints a line:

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

If the restore failed, leave `compose.yaml` as it is. If it worked and you want to go back to an older version, change the image of Plotgres in `compose.yaml` to the version you noted. In both cases, start Plotgres again with `docker compose up --detach --wait`.

### With your own PostgreSQL

If Plotgres shares its database with another application, its role may not be allowed to create a schema, which the restore needs. In that case, an administrator has to run this first, with the names of your database and role: `GRANT CREATE ON DATABASE shop TO plotgres`.

Open [the shell with `psql`](#with-your-own-postgresql). Choose the file and check that it is complete. Continue only if this prints a line:

```sh
file=plotgres-2026-01-31-120000.sql
grep '^-- PostgreSQL database dump complete' "$file"
```

In another terminal, stop Plotgres with `docker stop plotgres`. Then go back to the shell and restore. Use the role from `PLOTGRES_DATABASE_URL`, because it becomes the owner of the tables:

```sh
psql --host db.example.com --username plotgres --dbname plotgres \
  --no-psqlrc --quiet --single-transaction --set ON_ERROR_STOP=1 \
  --command 'ALTER SCHEMA plotgres RENAME TO plotgres_before_restore' --file "$file"
```

If the restore worked and you want to go back to an older version, don't start the old container again. Remove it with `docker rm plotgres`, and run your `docker run` command with the version you noted as the image. Otherwise, also after an error, start Plotgres again with `docker start plotgres`.

### Check it, then clean up

Sign in and check that everything is there. **Don't delete `plotgres_before_restore` until you have done this**, because it can be the only good copy of your data.

The next steps need `psql`. With Compose, open it with `docker compose exec postgres psql -U plotgres`.

If everything is there, delete the old data. This can't be undone. If your schema has [another name](#with-another-schema-name), change it here too, because `plotgres_before_restore` can belong to another Plotgres installation:

```sql
DROP SCHEMA plotgres_before_restore CASCADE;
```

If something is wrong, go back to the data from before the restore. Do the same if a restore fails because `plotgres_before_restore` already exists and you never checked that earlier restore. Stop Plotgres, then rename both schemas. If your schema has another name, change it in all four places:

```sql
BEGIN;
ALTER SCHEMA plotgres RENAME TO plotgres_bad_restore;
ALTER SCHEMA plotgres_before_restore RENAME TO plotgres;
COMMIT;
```

Start Plotgres with the version it had before the restore. You can then try again with another backup.

## Remove

With Compose:

```sh
docker compose down
```

This keeps the data in a Docker volume. Add `--volumes` to delete that as well, which can't be undone.

With `docker run`:

```sh
docker rm --force plotgres
```

This keeps the data in your PostgreSQL. An administrator can delete it with the commands below, which can't be undone.

If Plotgres has its own database:

```sql
DROP DATABASE plotgres;
DROP ROLE plotgres;
```

If it shares a database, **don't drop the database**. Connect to it and run the commands below, with the name of your database instead of `shop`. If your schema has [another name](#with-another-schema-name), change it in all three `DROP SCHEMA` lines, because the ones in the example can belong to another Plotgres installation:

```sql
DROP SCHEMA IF EXISTS plotgres_before_restore CASCADE;
DROP SCHEMA IF EXISTS plotgres_bad_restore CASCADE;
DROP SCHEMA plotgres CASCADE;
REVOKE CREATE ON DATABASE shop FROM plotgres;
DROP ROLE plotgres;
```

If PostgreSQL says that other objects depend on the role, look at them before you delete anything.

Keep the encryption key for as long as you keep a backup.

## Without Docker

Every [release](https://github.com/Sealos/plotgres/releases) since 0.3.0 also contains Plotgres as a single binary, for Linux on amd64 and arm64 and for Macs with Apple silicon. It's the same program as in the image and includes the web app. You need [your own PostgreSQL](#with-a-postgresql-you-already-have), so create the role and the database as described there first.

The steps below are for Linux distributions with systemd, such as Debian, Ubuntu or Fedora, and need `curl`, `openssl` and `sudo`. For a Mac, see [macOS](#macos).

### Download

In an empty folder, download the archive for your machine and verify its checksum:

```sh
name=plotgres_linux_$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
from=https://github.com/Sealos/plotgres/releases/latest/download
curl --fail --location --remote-name-all "$from/$name.tar.gz" "$from/SHA256SUMS" &&
  sha256sum --check --ignore-missing SHA256SUMS
```

Continue only if it says `OK`. For a specific version, replace `releases/latest/download` with `releases/download/v0.7.0`. <!-- x-release-please-version -->

The checksum shows that the download isn't damaged. It comes from the same place as the archive, so it doesn't prove who built it. For that, check the signature with the [GitHub CLI](https://cli.github.com), signed in with any account. If you downloaded a version other than the newest, put its number after `v`:

<!-- x-release-please-start-version -->

```sh
gh attestation verify "$name.tar.gz" --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v0.7.0
```

<!-- x-release-please-end -->

This fails if the file wasn't built from the code of this version by the workflow in the Plotgres repository.

The archive contains the program, a short readme, the Plotgres licence in `LICENSE`, and the licences of the software it includes in `THIRD-PARTY-LICENSES.txt`. In the image, both licence files are at `/`.

### Install the service

Install the program where only an administrator can change it, and print its version:

```sh
tar -xzf "$name.tar.gz" &&
  sudo install -m 755 "$name/plotgres" /usr/local/bin/plotgres &&
  /usr/local/bin/plotgres version
```

Create a system user for it that owns nothing and can't sign in:

```sh
sudo useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin plotgres
```

Create the settings file. Only `root` can read it; systemd passes the values to Plotgres. Run this command unchanged, and edit the file afterwards. If the file already exists, the command leaves it alone, because a new encryption key would make stored passwords unreadable:

```sh
sudo sh -c 'mkdir -p /etc/plotgres && { test -e /etc/plotgres/plotgres.env ||
  (umask 077 && key=$(openssl rand -base64 32) &&
    { echo "PLOTGRES_ENCRYPTION_KEY=$key"; cat; } > /etc/plotgres/plotgres.env); }' <<'END'
PLOTGRES_DATABASE_URL=postgres://plotgres:change-me@db.example.com:5432/plotgres?sslmode=verify-full
PLOTGRES_PUBLIC_URL=http://localhost:8080
PLOTGRES_LISTEN_ADDRESS=127.0.0.1:8080
END
```

Open the file with `sudoedit /etc/plotgres/plotgres.env` and put your own user, password, host and database into `PLOTGRES_DATABASE_URL`. If the password contains anything other than letters and digits, [encode it first](configuration.md#the-database-address). Don't put quotes around the values. If PostgreSQL runs on this machine, the host is `localhost`, and `sslmode=disable` is fine.

With `PLOTGRES_LISTEN_ADDRESS=127.0.0.1:8080`, Plotgres only accepts connections from this machine. To give other people access, leave that line as it is and put a [reverse proxy](reverse-proxy.md) with HTTPS on the same machine. Then set `PLOTGRES_PUBLIC_URL` to the `https://` address, and add `PLOTGRES_TRUSTED_PROXIES=127.0.0.1` for the proxy. All other [settings](configuration.md#all-settings) go into this file too.

Save this as `/etc/systemd/system/plotgres.service`:

```ini
[Unit]
Description=Plotgres
Documentation=https://plotgres.com/
Wants=network-online.target
After=network-online.target postgresql.service

[Service]
ExecStart=/usr/local/bin/plotgres
EnvironmentFile=/etc/plotgres/plotgres.env
User=plotgres
Group=plotgres
Restart=on-failure
RestartSec=5

# Plotgres only talks to the network. It writes no files and needs no rights.
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectProc=invisible
ProtectClock=yes
ProtectHostname=yes
ProtectControlGroups=yes
ProtectKernelLogs=yes
ProtectKernelModules=yes
ProtectKernelTunables=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallErrorNumber=EPERM

[Install]
WantedBy=multi-user.target
```

Start the service, and have it start at every boot:

```sh
sudo systemctl daemon-reload && sudo systemctl enable --now plotgres
```

Print the token you need to [create the administrator](#create-the-administrator). If nothing appears, wait a few seconds and try again:

```sh
sudo journalctl --unit plotgres --output cat | grep setup_token | tail -n 1
```

`curl http://localhost:8080/readyz` succeeds when Plotgres is ready. If it doesn't, `sudo journalctl --unit plotgres` shows why. After you change a setting, run `sudo systemctl restart plotgres`.

Because of `ProtectHome=yes`, Plotgres can't read files in home folders. If a setting points to a file, such as one that ends in `_FILE`, put the file in `/etc/plotgres` and make it readable by the user `plotgres`.

Other pages have commands that start with `docker compose exec plotgres /plotgres`. Without Docker, run them through systemd. For example, this creates [a password link for an administrator](sign-in.md#if-no-administrator-can-sign-in) who can't sign in:

```sh
sudo systemd-run --quiet --pipe --wait --uid plotgres --property EnvironmentFile=/etc/plotgres/plotgres.env \
  /usr/local/bin/plotgres password-link ada@example.com
```

### Update the program

Plotgres updates its tables when it starts, and an older version then refuses to start. The only way back is to restore a backup.

If several machines use the same database, stop Plotgres on all of them before you start the new version.

1. Read the [release notes](https://github.com/Sealos/plotgres/releases).
2. [Make a backup](#with-your-own-postgresql) and check that it is complete. The instructions use a container for `pg_dump` and `psql`. If this machine has the right version of both, you can do it [without the container](#backups-without-the-container).
3. [Download](#download) the new version into another empty folder, and check it.
4. In that folder, run the commands below. They unpack the new version, stop the old one, keep a copy of the old program and start the new one:

```sh
tar -xzf "$name.tar.gz" &&
  sudo systemctl stop plotgres &&
  sudo cp --preserve /usr/local/bin/plotgres "/usr/local/bin/plotgres-$(/usr/local/bin/plotgres version)" &&
  sudo install -m 755 "$name/plotgres" /usr/local/bin/plotgres &&
  sudo systemctl start plotgres
```

The copy has its version in the name, such as `/usr/local/bin/plotgres-1.2.3`. Keep it until you're sure that you won't go back.

### Backups without the container

Use these lines instead of `docker run` in [the instructions for backups](#with-your-own-postgresql). They change to the backup folder, make sure that only you can read new files, and take `sslmode` from your settings. Then continue with the instructions in the same terminal:

```sh
umask 077 && mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups && cd ~/plotgres-backups
export PGSSLMODE=$(sudo sed -n 's/^PLOTGRES_DATABASE_URL=.*[?&]sslmode=\([a-z-]*\).*/\1/p' /etc/plotgres/plotgres.env)
if [ "$PGSSLMODE" = verify-full ]; then export PGSSLROOTCERT=system; fi
```

If your `PLOTGRES_DATABASE_URL` has `sslrootcert`, also run `export PGSSLROOTCERT=` with the same path. If it has no `sslmode`, run `unset PGSSLMODE`.

### Go back to the version before

This also brings back the data from before the update, so everything people did since then is lost. Stop Plotgres:

```sh
sudo systemctl stop plotgres
```

[Restore the backup](#restore-a-backup) you made before the update, following the steps [for your own PostgreSQL](#with-your-own-postgresql-1). Skip those that stop, start or remove the container of Plotgres. If you use `psql` from this machine and have opened a new terminal, run the lines from [Backups without the container](#backups-without-the-container) again first.

If there was no error, put the old program back and start it. Replace `1.2.3` with its version:

```sh
sudo install -m 755 /usr/local/bin/plotgres-1.2.3 /usr/local/bin/plotgres &&
  sudo systemctl start plotgres
```

### Remove the program

```sh
sudo systemctl disable --now plotgres
sudo rm -f /etc/systemd/system/plotgres.service /usr/local/bin/plotgres
sudo find /usr/local/bin -name 'plotgres-[0-9]*' -delete
sudo systemctl daemon-reload && sudo userdel plotgres
```

This keeps the settings in `/etc/plotgres` and the data in your PostgreSQL, which you can [delete as well](#remove). The settings contain the encryption key. Keep it for as long as you keep a backup.

### macOS

You can try Plotgres in a terminal on a Mac with Apple silicon. On an Intel Mac, use [Docker](#with-a-new-postgresql). Work in an empty folder:

```sh
name=plotgres_darwin_arm64
from=https://github.com/Sealos/plotgres/releases/latest/download
curl --fail --location --remote-name-all "$from/$name.tar.gz" "$from/SHA256SUMS" &&
  shasum -a 256 --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz"
```

[Check the signature](#download) too. Then create `plotgres.env` as for [a PostgreSQL you already have](#with-a-postgresql-you-already-have), and start Plotgres. It prints the setup token and runs until you press Ctrl-C:

```sh
(
  while IFS= read -r line; do
    case $line in [A-Z]*=*) export "$line" ;; esac
  done < plotgres.env
  PLOTGRES_LISTEN_ADDRESS=127.0.0.1:8080 "$name/plotgres"
)
```

The program isn't signed with an Apple certificate or notarized. This makes no difference if you download it with `curl` as above. If you download the archive with a browser or another app that marks downloads, Gatekeeper refuses to open the program and says that it can't check it for malicious software. In that case, check the checksum and the signature, then download it again with `curl`, or allow this one program under **System Settings > Privacy & Security > Open Anyway**. Don't turn Gatekeeper off, because it protects you from other programs. On a Mac managed by an organization, programs like this one can be blocked. Use Docker there.

## Kubernetes

Use the Helm chart described in [Kubernetes](kubernetes.md). You can also install the chart with [Terraform](terraform.md).
