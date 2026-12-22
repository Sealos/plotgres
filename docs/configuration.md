# Configuration

Plotgres reads its settings from environment variables when it starts. There is no configuration file. After a change, create the container again: a restart alone keeps the old values. With Compose, `docker compose up --detach` does this. With `docker run`, remove the container with `docker rm --force plotgres` and [start it again](installation.md#with-a-postgresql-you-already-have). It holds no data.

Two settings are required: the address of its database and the encryption key. If a value is missing or wrong, Plotgres does not start. The log then lists every problem at once, and never shows a secret.

## All settings

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | required | Database where Plotgres keeps its own data. PostgreSQL 14 or later |
| `PLOTGRES_ENCRYPTION_KEY` | required, or the file | 32 bytes in base64. Create it with `openssl rand -base64 32` |
| `PLOTGRES_ENCRYPTION_KEY_FILE` | none | Path of a file that contains the key. Set this or the variable above, not both |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` | none | Comma-separated keys that can still decrypt, after you [replaced the encryption key](security.md#the-encryption-key) |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Path of a file that contains them. Set this or the variable above, not both |
| `PLOTGRES_ALLOWED_HOSTS` | every host | Comma-separated host names, addresses and networks that Plotgres may connect to, for example `db.example.com, 10.0.0.0/8`. `0.0.0.0`, link-local and cloud metadata addresses are refused even if listed. See [allowed hosts](#allowed-hosts) |
| `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres, for example `https://plotgres.example.com` |
| `PLOTGRES_TRUSTED_PROXIES` | none | Comma-separated addresses or networks of your reverse proxies, for example `10.0.0.5, 172.30.0.0/24` |
| `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Address and port to listen on inside the container |
| `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Rows in one CSV export |
| `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Size of the data in one CSV export |
| `PLOTGRES_HISTORY_DAYS` | 90 | Days that the [history of queries](#history-and-audit-log) is kept |
| `PLOTGRES_HISTORY_MAX_ROWS` | 500000 | Queries that the history has at most. The oldest are deleted first |
| `PLOTGRES_AUDIT_DAYS` | 365 | Days that the [audit log](#history-and-audit-log) is kept |
| `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

These are all the settings that exist today.

## The database address

`DATABASE_URL` looks like this:

```text
postgres://user:password@host:5432/database?sslmode=verify-full
```

Special characters in the password must be percent-encoded: `@` becomes `%40`, and `%` becomes `%25`. A password from `openssl rand -hex 24` has none. For any other, this command does it. Start it, type or paste the password, and press Enter:

```sh
head -n 1 | tr -d '\n' | od -An -v -tx1 | tr -d ' \n' | sed 's/../%&/g'; echo
```

It encodes every character, which is longer than necessary but always right. The password does not get into the history of your shell.

`sslmode` decides how the connection is protected:

| Value | Encrypted | Checks the certificate |
|---|---|---|
| `verify-full` | yes | yes, and that it belongs to this host |
| `require` | yes | no |
| `disable` | no | no |

Without `sslmode`, Plotgres tries encryption first and continues without it if the server has none. Set it, so that this cannot happen unnoticed.

The image contains the public certificate authorities. If your server uses a private one, mount its certificate into the container and add its path: `&sslrootcert=/ca.pem`.

This database is for Plotgres itself. The databases that you will want to explore are a different matter: see [a read-only role](security.md#a-read-only-role-for-your-data).

## The encryption key

The key protects the passwords of the databases that you connect. [Security](security.md#the-encryption-key) explains how to keep it safe. To read it from a file, for example a Docker secret, use `PLOTGRES_ENCRYPTION_KEY_FILE`. The container runs as user 65532, who must be able to read the file.

## The public address

Plotgres assumes that people open it with HTTPS. Then `PLOTGRES_PUBLIC_URL` is optional. You need it in two cases:

- **You use plain HTTP**, for example `http://localhost:8080` for a test. Without the setting, signing in fails with an explanation, because browsers do not send a protected cookie over plain HTTP. [When you add a proxy](reverse-proxy.md), change it to the `https://` address: with an `http://` address the session cookie is not protected.
- **A reverse proxy changes the `Host` header.** Without the setting, Plotgres can take requests of its own page for requests of another site and refuse them. Current browsers send another header that prevents this. Older ones do not.

The address must not have a path. Plotgres cannot run below a path such as `https://example.com/plotgres`.

## Allowed hosts

Without `PLOTGRES_ALLOWED_HOSTS`, administrators can connect every database that Plotgres can reach. With it, only those that the setting lists: exact host names, addresses, and networks such as `10.0.0.0/8`. A listed name is trusted whatever address it leads to.

Two kinds of addresses are special:

- `0.0.0.0`, link-local and multicast addresses, and those where cloud providers keep credentials, are always refused.
- Other addresses that start with `0.` have to be listed. OrbStack gives such an address to `host.docker.internal`, which leads to your own computer. To connect a database there, set `PLOTGRES_ALLOWED_HOSTS=host.docker.internal`, and add your other databases, separated by commas. A network counts only if it is within `0.0.0.0/8`, so `0.0.0.0/0` is not enough.

If an address is refused, the message tells administrators which one it is and what helps.

## Trusted proxies

Set `PLOTGRES_TRUSTED_PROXIES` when a reverse proxy is in front of Plotgres, and only then. [Behind a reverse proxy](reverse-proxy.md) explains why and shows a complete example.

## History and audit log

Plotgres stores every query that somebody runs, and what people do: who signed in, who changed users, access or connections, who exported or deleted something. Administrators see both under **Activity**. Old entries are deleted once an hour, also after Plotgres was stopped for a while.

- **The history** is kept for 90 days, and has at most 500,000 queries. A dashboard with 10 cards that refreshes every minute for 8 hours a day writes 4,800 a day, so it reaches both limits at about the same time. 500,000 queries of 400 characters take about 400 MB in the database of Plotgres. Whichever limit is stricter counts. Very long queries take more space, so lower the number if they are common.
- **The audit log** is kept for a year, because people often ask only months later who changed something. It has no limit on its size, except that only the newest 100,000 failed sign-ins stay: strangers can cause those.
- To keep days practically for ever, set 36500, which is 100 years. 0 is refused.
- PostgreSQL uses the space of deleted entries for new ones. It does not give it back to the disk by itself.

## Logs

Plotgres writes its log to standard error, one JSON object on each line. Only the reason why it could not start is plain text. Docker collects it: `docker compose logs plotgres`. Entries about a request have its `request_id`. An error on the screen shows the same one, so you can find what happened. The log has no passwords, session tokens or query strings, and no SQL, parameters or results of queries. If a connection fails, it can have the host, the database and the name of the database user. The [setup token](installation.md#create-the-administrator) is the exception: while there is no user, it is printed at each start, at every log level.
