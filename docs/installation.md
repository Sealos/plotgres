# Installation

Plotgres is one container, or [one program without Docker](#without-docker). It needs one PostgreSQL database, version 14 or later, where it keeps its own data: users, connections, questions, dashboards and the results of scheduled questions. Nothing else has to be installed.

> **Plotgres is young.** [Make backups](#back-up). [Is it for you?](who-it-is-for.md) says for whom it is, and what is missing.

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

If you used `docker run`, the command is `docker logs plotgres 2>&1 | grep setup_token | tail -n 1`. [Without Docker](#install-the-service), the log is in the journal. If nothing appears, there is already a user.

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

Plotgres updates its tables when it starts. The only way back to an older version is to restore a backup, so do this in order. For the program without Docker, see [below](#update-the-program).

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

Do the same for **version 0.4.0**. While an instance of 0.3.0 runs beside it, that one fails to save a new text on a dashboard, with an error, and does not ask for a [second factor](security.md#a-second-factor) that somebody has just set up.

Do it for **version 0.5.0** too. An instance of 0.4.1 does not know cohorts and pasted lists. Questions with them are wrong there or fail, and one with cohorts loses them when somebody saves it there.

Do it for **version 0.6.0** as well. An instance of 0.5.0 does not have its new tables and columns: it does not know funnels, gauges, box plots and maps of regions. Questions with them are wrong there or fail, and one with box plots loses them when somebody saves it there. It also lets somebody whose account came from [a file](files.md) choose a password without an invitation.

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

## Without Docker

From version 0.3.0 on, each [release](https://github.com/Sealos/plotgres/releases) also has Plotgres as a single program, for Linux on amd64 and arm64, and for Macs with Apple silicon. It is the same program as in the image, with the web app inside. It needs [a PostgreSQL that you already have](#with-a-postgresql-you-already-have), so first create the role and the database as described there.

This part is for a Linux with systemd, such as Debian, Ubuntu or Fedora, and asks for `curl`, `openssl` and `sudo`. For a Mac, see [macOS](#macos).

### Download

Use an empty folder. This gets the archive for your machine and the list of checksums, and compares them:

```sh
name=plotgres_linux_$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
from=https://github.com/Sealos/plotgres/releases/latest/download
curl --fail --location --remote-name-all "$from/$name.tar.gz" "$from/SHA256SUMS" &&
  sha256sum --check --ignore-missing SHA256SUMS
```

Go on only if it says `OK`. For a certain version, write `releases/download/v0.3.0` instead of `releases/latest/download`.

The checksums show that nothing was damaged on the way. They come from the same place as the archive, so they do not show who made it. The signature does. To check it, you need the [GitHub CLI](https://cli.github.com), signed in with any account. Replace `0.3.0` with the version that you want, for example the newest on the [page of the releases](https://github.com/Sealos/plotgres/releases):

```sh
gh attestation verify "$name.tar.gz" --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v0.3.0
```

This fails if the file was not built by the workflow of this repository, from the code of this version.

The archive has the program, a short text and two files with licences: `LICENSE` is that of Plotgres, and `THIRD-PARTY-LICENSES.txt` has those of the software inside it. In the image, both are at `/`.

### Install the service

Put the program where only an administrator can change it, and look at its version:

```sh
tar -xzf "$name.tar.gz" &&
  sudo install -m 755 "$name/plotgres" /usr/local/bin/plotgres &&
  /usr/local/bin/plotgres version
```

Create a user for it, which owns nothing and cannot sign in:

```sh
sudo useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin plotgres
```

Create a file for the settings that only `root` can read. systemd reads it and hands the values to Plotgres. Run this command as it is. It does nothing if the file already exists, because a new key would make stored passwords unreadable:

```sh
sudo sh -c 'mkdir -p /etc/plotgres && { test -e /etc/plotgres/plotgres.env ||
  (umask 077 && key=$(openssl rand -base64 32) &&
    { echo "PLOTGRES_ENCRYPTION_KEY=$key"; cat; } > /etc/plotgres/plotgres.env); }' <<'END'
DATABASE_URL=postgres://plotgres:change-me@db.example.com:5432/plotgres?sslmode=verify-full
PLOTGRES_PUBLIC_URL=http://localhost:8080
PLOTGRES_LISTEN_ADDRESS=127.0.0.1:8080
END
```

Now open it with `sudoedit /etc/plotgres/plotgres.env`. In the line `DATABASE_URL`, replace the user, the password, the host and the database. If the password has anything other than letters and digits, [encode it first](configuration.md#the-database-address). Do not put quotes around the values. If PostgreSQL runs on this machine, the host is `localhost`, and `sslmode=disable` is fine.

`PLOTGRES_LISTEN_ADDRESS` lets only this machine open Plotgres. To let other people use it, leave it as it is, and put a [reverse proxy](reverse-proxy.md) with HTTPS on the same machine. Then `PLOTGRES_PUBLIC_URL` must be the `https://` address, and `PLOTGRES_TRUSTED_PROXIES=127.0.0.1` the proxy. Every other [setting](configuration.md#all-settings) goes into this file too.

Save this as `/etc/systemd/system/plotgres.service`:

```ini
[Unit]
Description=Plotgres
Documentation=https://sealos.github.io/plotgres/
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

Start it, now and whenever the machine starts:

```sh
sudo systemctl daemon-reload && sudo systemctl enable --now plotgres
```

This prints the token with which you [create the administrator](#create-the-administrator). If it prints nothing at first, wait a few seconds:

```sh
sudo journalctl --unit plotgres --output cat | grep setup_token | tail -n 1
```

- `curl http://localhost:8080/readyz` succeeds when Plotgres is ready. If it is not, `sudo journalctl --unit plotgres` says why.
- After you change a setting, run `sudo systemctl restart plotgres`.
- With `ProtectHome=yes`, Plotgres cannot see files in home folders. Put a file that a setting names, such as one that ends in `_FILE`, into `/etc/plotgres`. The user `plotgres` must be able to read it.

The other documents have commands that start with `docker compose exec plotgres /plotgres`. Here, write this instead, for example to get [a link for an administrator](sign-in.md#if-no-administrator-can-sign-in) who cannot sign in:

```sh
sudo systemd-run --quiet --pipe --wait --uid plotgres --property EnvironmentFile=/etc/plotgres/plotgres.env \
  /usr/local/bin/plotgres password-link ada@example.com
```

### Update the program

Plotgres updates its tables when it starts, and then the older version refuses to start. The only way back is to restore a backup.

1. Read the [release notes](https://github.com/Sealos/plotgres/releases).
2. [Make a backup](#with-your-own-postgresql), and check that it is complete. That part uses a container to get `pg_dump` and `psql`. If this machine has them in the version that it asks for, run [these lines](#backups-without-the-container) in place of `docker run`.
3. [Download](#download) the new version into another empty folder, and check it.
4. In that folder, unpack it. Then stop the old version **before** the new one starts, keep the old program, and start the new one:

```sh
tar -xzf "$name.tar.gz" &&
  sudo systemctl stop plotgres &&
  sudo cp --preserve /usr/local/bin/plotgres "/usr/local/bin/plotgres-$(/usr/local/bin/plotgres version)" &&
  sudo install -m 755 "$name/plotgres" /usr/local/bin/plotgres &&
  sudo systemctl start plotgres
```

The old program stays beside the new one, with its version in the name, such as `/usr/local/bin/plotgres-0.3.0`. Keep it until you are sure that you do not want to go back.

If several machines use the same database, stop Plotgres on all of them first.

### Backups without the container

These lines go to the folder for backups, where new files are only for you, and take the kind of encryption from your settings. They are in place of `docker run` in [the part about backups](#with-your-own-postgresql). What follows there stays the same, in the same terminal:

```sh
umask 077 && mkdir -p ~/plotgres-backups && chmod 700 ~/plotgres-backups && cd ~/plotgres-backups
export PGSSLMODE=$(sudo sed -n 's/^DATABASE_URL=.*[?&]sslmode=\([a-z-]*\).*/\1/p' /etc/plotgres/plotgres.env)
if [ "$PGSSLMODE" = verify-full ]; then export PGSSLROOTCERT=system; fi
```

If your `DATABASE_URL` has `sslrootcert`, also run `export PGSSLROOTCERT=` with the same path. If it has no `sslmode`, run `unset PGSSLMODE`.

### Go back to the version before

This also brings back the data from before the update. What people did since then is lost. Stop Plotgres:

```sh
sudo systemctl stop plotgres
```

Now [restore the backup](#restore-a-backup) that you made before the update, with your own PostgreSQL. Where it speaks of the container, do nothing. Without the container, first run [these lines](#backups-without-the-container) again if the terminal is a new one. If there was no error, put the old program back and start it. Replace `0.3.0` with its version:

```sh
sudo install -m 755 /usr/local/bin/plotgres-0.3.0 /usr/local/bin/plotgres &&
  sudo systemctl start plotgres
```

### Remove the program

```sh
sudo systemctl disable --now plotgres
sudo rm -f /etc/systemd/system/plotgres.service /usr/local/bin/plotgres
sudo find /usr/local/bin -name 'plotgres-[0-9]*' -delete
sudo systemctl daemon-reload && sudo userdel plotgres
```

This keeps the data in your PostgreSQL, which you can [delete as well](#remove), and the settings in `/etc/plotgres`. The encryption key is there: keep it for as long as you keep a backup.

### macOS

This is for trying Plotgres on a Mac, in a terminal. It needs a Mac with Apple silicon. For one with Intel, use [Docker](#with-a-new-postgresql). Use an empty folder:

```sh
name=plotgres_darwin_arm64
from=https://github.com/Sealos/plotgres/releases/latest/download
curl --fail --location --remote-name-all "$from/$name.tar.gz" "$from/SHA256SUMS" &&
  shasum -a 256 --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz"
```

[Check the signature](#download) too. Then create `plotgres.env` as for [a PostgreSQL that you already have](#with-a-postgresql-you-already-have), and start Plotgres. It runs until you press Ctrl-C, and shows the token for the administrator:

```sh
(
  while IFS= read -r line; do
    case $line in [A-Z]*=*) export "$line" ;; esac
  done < plotgres.env
  PLOTGRES_LISTEN_ADDRESS=127.0.0.1:8080 "$name/plotgres"
)
```

**Gatekeeper.** The program is not signed with a certificate of Apple and not notarised, so Apple has not looked at it. macOS checks this for files that a browser or another app marked as downloaded, and refuses to open them: it says that it cannot check the program for malicious software. `curl` sets no such mark, so the commands above work without a question. If you downloaded the archive with a browser and macOS refuses the program, check the checksum and the signature, and download it with `curl` or allow only this program, under **System Settings > Privacy & Security > Open Anyway**. Do not turn Gatekeeper off: it protects you from other programs. A Mac that an organization manages can forbid programs like this one. Use Docker there.

## Kubernetes

There is a Helm chart. See [Kubernetes](kubernetes.md). To install it with Terraform, see [Terraform](terraform.md).
