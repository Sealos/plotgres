# Configuration

<!--
title: Settings: every environment variable of Plotgres
description: Every setting of Plotgres with its default: the database, the public address, email, Slack, Microsoft Teams, webhooks, limits and logs.
-->

Plotgres reads its settings from environment variables when it starts. There is no configuration file. [Add or change a setting](#add-or-change-a-setting) says where to write them.

Two settings are required: the address of its database and the encryption key. If a value is missing or wrong, Plotgres does not start. The log then lists every problem at once, and never shows a secret.

## All settings

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_DATABASE_URL` | required | Database where Plotgres keeps its own data. PostgreSQL 14 or later |
| `PLOTGRES_DATABASE_SCHEMA` | `plotgres` | [Schema](#the-schema) of that database for the tables of Plotgres |
| `PLOTGRES_DATABASE_CONNECTIONS` | 20 | [Connections](#connections-to-the-database-of-plotgres) to that database at the same time |
| `PLOTGRES_ENCRYPTION_KEY` | required, or the file | 32 bytes in base64. Create it with `openssl rand -base64 32` |
| `PLOTGRES_ENCRYPTION_KEY_FILE` | none | Path of a file that contains the key. Set this or the variable above, not both |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` | none | Comma-separated keys that can still decrypt, after you [replaced the encryption key](security.md#replace-the-key) |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Path of a file that contains them. Set this or the variable above, not both |
| `PLOTGRES_ALLOWED_HOSTS` | every host | Comma-separated host names, addresses and networks that Plotgres may connect to, for example `db.example.com, 10.0.0.0/8`. `0.0.0.0`, link-local and cloud metadata addresses are refused even if listed. See [allowed hosts](#allowed-hosts) |
| `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres, for example `https://plotgres.example.com` or `https://example.com/analytics`. See [the public address](#the-public-address) |
| `PLOTGRES_TRUSTED_PROXIES` | none | Comma-separated addresses or networks of your reverse proxies, for example `10.0.0.5, 172.30.0.0/24` |
| `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Address and port to listen on. In a container, leave it as it is |
| `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Rows in one export, as CSV or to Excel |
| `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Size of the data in one export |
| `PLOTGRES_HISTORY_DAYS` | 90 | Days that the [history of queries](#history-and-audit-log) is kept |
| `PLOTGRES_HISTORY_MAX_ROWS` | 500000 | Queries that the history has at most. The oldest are deleted first |
| `PLOTGRES_AUDIT_DAYS` | 365 | Days that the [audit log](#history-and-audit-log) is kept |
| `PLOTGRES_VERSION_DAYS` | 365 | Days that an [earlier version](daily-use.md#version-history) of a question or a dashboard is kept, from when it was replaced |
| `PLOTGRES_VERSION_MAX_COUNT` | 100 | Earlier versions of each question and each dashboard. A lower number deletes the oldest ones when it is saved next |
| `PLOTGRES_SECRETS_DIRECTORY` | none | Full path of a directory with secrets that [files with connections](files.md#secrets) can name |
| `PLOTGRES_RESULT_MAX_MEGABYTES` | 10 | Size of one [stored result](#stored-results), as it is stored, so compressed |
| `PLOTGRES_RESULT_TOTAL_MEGABYTES` | 1000 | Size of all stored results together. The oldest are deleted first |
| `PLOTGRES_RESULT_DAYS` | 35 | Days that a stored result is kept, unless a newer one replaces it |
| `PLOTGRES_SCHEDULES_PER_USER` | 50 | Scheduled questions that one person can have |
| `PLOTGRES_ALERTS_PER_USER` | 20 | [Alerts](daily-use.md#alerts) that one person can have |
| `PLOTGRES_REPORTS_PER_USER` | 20 | [Reports](daily-use.md#reports) that one person can have |
| `PLOTGRES_MAP_TILES_URL` | none | Server for the pictures [below maps](#maps), for example `https://tiles.example.com/{z}/{x}/{y}.png` |
| `PLOTGRES_MAP_ATTRIBUTION` | none | Who made these pictures, as their licence asks. Needed with the variable above |
| `PLOTGRES_PUBLIC_LINKS` | an administrator decides, off at first | `true` allows [public links](sharing.md) of dashboards, for people without an account. `false` forbids them, and stops those that exist |
| `PLOTGRES_SIGNED_EMBEDDING` | an administrator decides, off at first | `true` allows other sites to show dashboards [with tokens that they sign](embedding.md), so that each visitor sees only their own rows. `false` forbids it, and stops those that exist |
| `PLOTGRES_EMBED_ORIGINS` | an administrator decides, none at first | Comma-separated sites that may show public links and embedded dashboards in a frame, for example `https://intranet.example.com, https://www.example.com:8443`. At most 50. No path, no `*`, no IPv6 address and no host with an underscore. `none` forbids it |
| `PLOTGRES_API_TOKENS` | an administrator decides, off at first | `true` allows access tokens, with which [programs use the API](public-api.md). `false` forbids them, and stops those that exist |
| `PLOTGRES_API_TOKEN_MAX_DAYS` | an administrator decides, 90 at first | After how many days a new token expires at the latest, from 1 to 3650 |
| `PLOTGRES_API_TOKEN_SIGN_IN_DAYS` | an administrator decides, 30 at first | [The tokens of people without a password, or with something from a group,](public-api.md#when-people-leave) pause after this many days without a sign-in, from 0 to 3650. **With 0 they pause only when [the time for groups](sign-in.md#when-changes-apply) is over, if there is one**, and whoever leaves keeps their access through a token until you deactivate them in Plotgres |
| `PLOTGRES_MCP` | an administrator decides, off at first | `true` allows [the MCP server](public-api.md#the-mcp-server), with which AI applications read data with an access token. It also needs access tokens. `false` forbids it |
| `PLOTGRES_MCP_APPLICATION_HOSTS` | an administrator decides, none at first | Comma-separated hosts whose applications people can [connect to the MCP server by signing in](public-api.md#connect-by-signing-in), for example `claude.ai, vscode.dev`. At most 50. A host can have a port, such as `app.example.com:8443`. No `https://`, no path and no `*`. It needs `PLOTGRES_PUBLIC_URL` with `https://`, and access tokens and the MCP server. `none` forbids it |
| `PLOTGRES_PASSWORD_SIGN_IN` | `true` | `false` [turns off passwords](sign-in.md#turn-off-passwords). It needs one of the providers below |
| `PLOTGRES_REQUIRE_SECOND_FACTOR` | an administrator decides, off at first | `true` asks everyone who signs in with a password for [two-factor authentication](security.md#two-factor-authentication-2fa) too. `false` asks only those who set one up |
| `PLOTGRES_SMTP_HOST` | none | Server that takes [email](#email), only its name. Without it, Plotgres sends none |
| `PLOTGRES_SMTP_PORT` | 587 | Port of that server. The default is 465 with `PLOTGRES_SMTP_TLS=tls`, and 25 with `disable` |
| `PLOTGRES_SMTP_TLS` | `starttls` | `starttls`, `tls` or `disable` |
| `PLOTGRES_SMTP_USERNAME` | none | User of that server, if it needs one |
| `PLOTGRES_SMTP_PASSWORD` | none | Its password |
| `PLOTGRES_SMTP_PASSWORD_FILE` | none | Path of a file that contains the password. Set this or the variable above, not both |
| `PLOTGRES_SMTP_FROM` | required with a host | Address that the email comes from, for example `Plotgres <plotgres@example.com>` |
| `PLOTGRES_SMTP_ALLOWED_DOMAINS` | every domain | Comma-separated domains that email may go to, for example `example.com, example.org`. Subdomains have to be listed too |
| `PLOTGRES_SLACK_WEBHOOK_URL` | none | Address of an incoming webhook of [Slack](#slack), for one channel |
| `PLOTGRES_SLACK_WEBHOOK_URL_FILE` | none | Path of a file that contains the address. Set this or the variable above, not both |
| `PLOTGRES_SLACK_BOT_TOKEN` | none | Bot token of a Slack app, for several channels. Set this or a webhook, not both |
| `PLOTGRES_SLACK_BOT_TOKEN_FILE` | none | Path of a file that contains the token. Set this or the variable above, not both |
| `PLOTGRES_SLACK_DEFAULT_CHANNEL` | required with a token | Channel that is suggested: a name such as `#alerts`, or an ID such as `C0123456789` |
| `PLOTGRES_SLACK_CHANNELS` | only the default one | Comma-separated names or IDs of other channels that may be used |
| `PLOTGRES_TEAMS_WEBHOOKS` | none | Addresses of workflows in [Microsoft Teams](#microsoft-teams), each with a name: `Sales=https://…, Stock=https://…`, or one on each line |
| `PLOTGRES_TEAMS_WEBHOOKS_FILE` | none | Path of a file that contains the list. Set this or the variable above, not both |
| `PLOTGRES_WEBHOOKS` | none | Addresses of [webhooks](#webhooks), written in the same way |
| `PLOTGRES_WEBHOOKS_FILE` | none | Path of a file that contains the list. Set this or the variable above, not both |
| `PLOTGRES_WEBHOOK_SECRETS` | required with webhooks | What signs the messages, for each name in the list: `Stock=whsec_…` |
| `PLOTGRES_WEBHOOK_SECRETS_FILE` | none | Path of a file that contains the secrets. Set this or the variable above, not both |
| `PLOTGRES_SQL_HELP_PROVIDER` | none | Turns on the [AI SQL assistant](#ai-sql-assistant), with a language model: `anthropic`, or `chat_completions` for most other services and for a server of your own |
| `PLOTGRES_SQL_HELP_URL` | `https://api.anthropic.com` for `anthropic` | Address of the model: what comes before `/chat/completions`, or before `/v1/messages`. Required with `chat_completions` |
| `PLOTGRES_SQL_HELP_MODEL` | required with a provider | The name that the provider gives the model |
| `PLOTGRES_SQL_HELP_KEY` | none | Key for the model. Required with `anthropic` |
| `PLOTGRES_SQL_HELP_KEY_FILE` | none | Path of a file that contains the key. Set this or the variable above, not both |
| `PLOTGRES_SQL_HELP_PER_USER` | 30 | How many requests one person can send to the model within an hour |
| `PLOTGRES_SQL_HELP_TOTAL` | 1000 | How many requests all people together can send within a day |
| `PLOTGRES_SQL_HELP_MAX_KILOBYTES` | 40 | Size of one request, from 1 to 1000. The schema of a large database is cut to it |
| `PLOTGRES_SQL_HELP_TIMEOUT_SECONDS` | 120 | How long an answer can take, from 1 to 900 |
| `PLOTGRES_DUE_WORK` | `background` | Who runs schedules, alerts and reports: `background` for Plotgres itself, `route` for [something that calls it](#due-work), or `off` for nobody |
| `PLOTGRES_CRON_SECRET` | required with `route`, or the file | What a caller of the route sends, at least 16 characters. Create it with `openssl rand -hex 32` |
| `PLOTGRES_CRON_SECRET_FILE` | none | Path of a file that contains the secret. Set this or the variable above, not both |
| `PLOTGRES_CRON_SECONDS` | 50 | How long one call of the route can take, from 15 to 3600 |
| `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

### Sign-in providers

All of these are optional. [Sign-in providers](sign-in.md) explains them step by step. As soon as one variable of a provider is set, those marked as required are needed, and `PLOTGRES_PUBLIC_URL` too.

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_OIDC_ISSUER` | required | Address of any provider with OpenID Connect, for example `https://login.example.com/realms/example` |
| `PLOTGRES_OIDC_CLIENT_ID` | required | Client ID |
| `PLOTGRES_OIDC_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_OIDC_CLIENT_SECRET_FILE` | none | Path of a file that contains it. Set this or the variable above, not both |
| `PLOTGRES_OIDC_NAME` | `single sign-on` | Name on the button, after "Sign in with" |
| `PLOTGRES_OIDC_ALLOWED_DOMAINS` | everyone | Comma-separated domains. Only people with a verified email there can sign in |
| `PLOTGRES_OIDC_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, only people whom an administrator added can sign in. Needs the domains |
| `PLOTGRES_OIDC_GROUPS_CLAIM` | none | Claim with [the groups](sign-in.md#groups) of a person, such as `groups`, or `/realm_access/roles` for one inside another. Without it, groups are not read |
| `PLOTGRES_OIDC_GROUPS_SCOPE` | none | A scope that the provider needs to send groups. Dex, for example, needs `groups` |
| `PLOTGRES_OIDC_VIEWER_GROUPS` | none | Names of groups, separated by semicolons. Their people are viewers. This and the next three need `PLOTGRES_OIDC_GROUPS_CLAIM` |
| `PLOTGRES_OIDC_EDITOR_GROUPS` | none | Names of groups, separated by semicolons. Their people are editors |
| `PLOTGRES_OIDC_ADMINISTRATOR_GROUPS` | none | The same for administrators. Needs the next one |
| `PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides about that](sign-in.md#administrators-from-groups) |
| `PLOTGRES_GOOGLE_CLIENT_ID` | required | Client ID from the Google Cloud console |
| `PLOTGRES_GOOGLE_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_GOOGLE_CLIENT_SECRET_FILE` | none | Path of a file that contains it. Set this or the variable above, not both |
| `PLOTGRES_GOOGLE_ALLOWED_DOMAINS` | everyone | Comma-separated domains of Google Workspace. Only accounts of these organizations can sign in |
| `PLOTGRES_GOOGLE_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, only people whom an administrator added can sign in. Needs the domains |
| `PLOTGRES_MICROSOFT_CLIENT_ID` | required | Application (client) ID from Microsoft Entra |
| `PLOTGRES_MICROSOFT_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE` | none | Path of a file that contains it. Set this or the variable above, not both |
| `PLOTGRES_MICROSOFT_TENANTS` | required | Comma-separated directory (tenant) IDs whose people can sign in. `consumers` stands for personal accounts |
| `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` | everyone in the tenants | Comma-separated domains. Only people with a verified email there can sign in, and the email connects them to their account. [Set it if the directory has guests](sign-in.md#microsoft) |
| `PLOTGRES_MICROSOFT_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, only people whom an administrator added can sign in |
| `PLOTGRES_MICROSOFT_GROUPS_CLAIM` | none | `groups` or `roles`: the claim with [the groups](sign-in.md#groups) of a person. Without it, groups are not read |
| `PLOTGRES_MICROSOFT_VIEWER_GROUPS` | none | Object IDs of groups, separated by semicolons. Their people are viewers. This and the next three need `PLOTGRES_MICROSOFT_GROUPS_CLAIM` |
| `PLOTGRES_MICROSOFT_EDITOR_GROUPS` | none | Object IDs of groups, separated by semicolons. Their people are editors |
| `PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS` | none | The same for administrators. Needs the next one |
| `PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides about that](sign-in.md#administrators-from-groups) |
| `PLOTGRES_SAML_METADATA_URL` | required, or the file | Address where a provider with [SAML](sign-in.md#saml) describes itself. Plotgres reads it again every hour |
| `PLOTGRES_SAML_METADATA_FILE` | none | Path of a file with the same. Set this or the variable above, not both |
| `PLOTGRES_SAML_ENTITY_ID` | address of the metadata of Plotgres | What Plotgres is called at the provider: an address or another URI |
| `PLOTGRES_SAML_NAME` | `single sign-on` | Name on the button, after "Sign in with" |
| `PLOTGRES_SAML_EMAIL_ATTRIBUTE` | `email` | Name of the attribute with the email |
| `PLOTGRES_SAML_NAME_ATTRIBUTE` | `name` | Name of the attribute with the name of the person |
| `PLOTGRES_SAML_ID_ATTRIBUTE` | none | Name of an attribute that never changes and is never given to someone else. Without it, people are known by their [persistent NameID](sign-in.md#who-someone-is) |
| `PLOTGRES_SAML_ALLOWED_DOMAINS` | everyone | Comma-separated domains. Only people with an email there can sign in |
| `PLOTGRES_SAML_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, only people whom an administrator added can sign in. Needs the domains |
| `PLOTGRES_SAML_GROUPS_ATTRIBUTE` | none | Name of the attribute with [the groups](sign-in.md#groups) of a person. Without it, groups are not read |
| `PLOTGRES_SAML_VIEWER_GROUPS` | none | Names of groups, separated by semicolons. Their people are viewers. This and the next three need `PLOTGRES_SAML_GROUPS_ATTRIBUTE` |
| `PLOTGRES_SAML_EDITOR_GROUPS` | none | Names of groups, separated by semicolons. Their people are editors |
| `PLOTGRES_SAML_ADMINISTRATOR_GROUPS` | none | The same for administrators. Needs the next one |
| `PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides about that](sign-in.md#administrators-from-groups) |

These are all the settings of the server. The limits of queries are not here: an administrator sets them for each connection, in Plotgres.

## Add or change a setting

After a change, the container has to be created again: a restart alone keeps the old values. The container holds no data. With Kubernetes, use the [values of the chart](kubernetes.md#settings) instead. [Without Docker](installation.md#install-the-service), change `/etc/plotgres/plotgres.env` and restart the service.

**With Compose**, add a line under `environment:` of the service `plotgres` in `compose.yaml`. Put the value in quotes:

```yaml
    environment:
      # ... the lines that are already there
      PLOTGRES_LOG_LEVEL: "debug"
```

Then run `docker compose up --detach --wait`.

**A line in `.env` alone has no effect.** Compose passes only what is under `environment:` to Plotgres. Secrets still belong in `.env`, so they need both lines. For example, write `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS=...` in `.env`, and in `compose.yaml`:

```yaml
      PLOTGRES_PREVIOUS_ENCRYPTION_KEYS: ${PLOTGRES_PREVIOUS_ENCRYPTION_KEYS:?}
```

**With `docker run`**, add a line to `plotgres.env`, without quotes:

```text
PLOTGRES_LOG_LEVEL=debug
```

Then remove the container with `docker rm --force plotgres`, and run your [`docker run` command](installation.md#with-a-postgresql-you-already-have) again.

**A setting that ends in `_FILE`** also needs the file inside the container. Add it as a volume that is only read: `volumes: ["./key:/run/key:ro"]` in the service `plotgres`, or `--volume "$PWD/key:/run/key:ro"` for `docker run`. Then the value is `/run/key`. The container runs as user 65532, who must be able to read the file: on Linux, `sudo chown 65532 key`. Remove the line of the same setting without `_FILE`.

## A database on the same machine

Inside a container, `localhost` is the container itself. For a PostgreSQL that runs on the same machine, but not in the same Compose file, use the host `host.docker.internal`.

- **Docker Desktop** knows this name. Nothing else is needed.
- **Docker on Linux** has to be told. With Compose, add this line to the service `plotgres` in `compose.yaml`, beside `ports:`, and run `docker compose up --detach --wait`:

  ```yaml
      extra_hosts: ["host.docker.internal:host-gateway"]
  ```

  With `docker run`, add `--add-host host.docker.internal:host-gateway` to the command.

  PostgreSQL must also accept connections from Docker: `listen_addresses` has to include the address of the Docker bridge, usually `172.17.0.1`, and `pg_hba.conf` needs a line for the network of the container, for example `host shop plotgres_reader 172.18.0.0/16 scram-sha-256`. For the database in `PLOTGRES_DATABASE_URL`, write its own name and user. This prints the network for `docker run`, even before Plotgres runs:

  ```sh
  docker network inspect --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' bridge
  ```

  With Compose, run `docker compose up --detach` first, even if Plotgres does not start yet, because this creates the network. Find its name with `docker network ls`: it is the name of your folder in a simpler form, and ends in `_default`. Write that name instead of `bridge`. If you use `--network` with `docker run`, write the name of that network.

  Restart PostgreSQL after these changes. If there is a firewall, it must let the connection through.
- **OrbStack** knows the name, but gives it an address that Plotgres connects to only if you list it. This is not needed for `PLOTGRES_DATABASE_URL`, only for the databases that you connect in Plotgres. [Add the setting](#add-or-change-a-setting) `PLOTGRES_ALLOWED_HOSTS` with the value `host.docker.internal`. From then on, Plotgres connects only to what is listed, so add your other databases too, separated by commas: `host.docker.internal, db.example.com`. The [example of the guide](getting-started.md#the-example) has the host `postgres`.

## The database address

`PLOTGRES_DATABASE_URL` looks like this:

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

The image contains the public certificate authorities. If your server uses a private one, add its certificate as a volume, as for [a setting that ends in `_FILE`](#add-or-change-a-setting), and add its path: `&sslrootcert=/run/ca.pem`.

This database is for Plotgres itself. You connect the databases that you want to explore in Plotgres itself, with another role: see [a read-only role](security.md#a-read-only-role-for-your-data).

## Connections to the database of Plotgres

Plotgres opens connections to its own database when it needs them, up to 20, and closes those that nobody needed for 5 minutes. They are not those to the databases that you analyse, which each have [a limit of their own](security.md#what-plotgres-does). Every page and every card asks Plotgres's database a few short questions, so 20 are enough for hundreds of people, also on a server with one processor.

- `PLOTGRES_DATABASE_CONNECTIONS` changes the number, from 1 to 1,000. A server of PostgreSQL usually allows 100 in all. Count each instance of Plotgres, and one more during an update.
- Raise it if the database is far away, so that each question takes long, and pages become slow when many people come at once.
- Lower it, for example to 8, if the database is on the same machine and has little memory. Each connection takes about 8 MB there once it was used for dashboards.
- Visitors with [public links](sharing.md) get at most half of them.
- `pool_max_conns` in `PLOTGRES_DATABASE_URL` does the same. Set only one of the two.

## The schema

Plotgres keeps its tables in a schema of its own, called `plotgres`. Most people never need another name. Set `PLOTGRES_DATABASE_SCHEMA` if your server has rules for names, or if two installations share one database. Each then needs its own name, and nothing else has to be done.

- Write the name as it is, without quotes around it for PostgreSQL. Capital letters and spaces count: `Reports` is not `reports`.
- It can have up to 63 bytes. `public`, `information_schema` and names that start with `pg_` are refused, and also an empty value, a space at the start or the end, control characters and `$$`.
- Do not use a schema that has tables of another program. Plotgres refuses connections whose role can read anything in its schema.

**Every Plotgres that connects to this database needs a version that has this setting.** Version 0.2.0 and older recognise the data of a Plotgres only if its schema is called `plotgres`. They do not refuse a role that can read a schema with another name, and they show its tables. People who write SQL there could then read what is in it: the hashes of passwords and sessions, the email addresses of users, saved questions, and the history of queries. Passwords of connections and stored results are encrypted. This is about other installations in the same database, and about those elsewhere that have a connection to it. Update them first. An older version also ignores the setting, so before you go back to one, rename the schema to `plotgres` again.

Plotgres creates the schema if its role may. Otherwise create it as an administrator, here for the role `plotgres`. To run Plotgres, it needs no other right in the database:

```sql
CREATE SCHEMA reports;
GRANT USAGE, CREATE ON SCHEMA reports TO plotgres;
```

If this role should also [restore backups](installation.md#restore-a-backup), make it the owner instead, with `CREATE SCHEMA reports AUTHORIZATION plotgres`. For the restore itself, it must also be allowed to create schemas.

### Rename the schema

If you only change the setting, Plotgres makes a new schema and starts empty. It then warns in the log that the database has the data of another Plotgres, at each start until the first user exists. Nothing is lost: set the old name again.

To keep your data, [make a backup](installation.md#back-up) and stop Plotgres, every instance of it. Rename the schema, as its owner with the right to create schemas in the database, or as a superuser. A name with capital letters, spaces or other special characters needs double quotes here:

```sql
ALTER SCHEMA plotgres RENAME TO reports;
```

Then change the setting, and start Plotgres again. If PostgreSQL says that the new schema already exists, Plotgres has made it when it started with the new setting. If nobody has used it, delete it first with `DROP SCHEMA reports CASCADE`. **This deletes everything in it**, so check twice that it is not the one with your data.

## The encryption key

The key protects the passwords of the databases that you connect. [Security](security.md#the-encryption-key) explains how to keep it safe. To read it from a file, for example a Docker secret, use [`PLOTGRES_ENCRYPTION_KEY_FILE`](#add-or-change-a-setting).

## The public address

Plotgres assumes that people open it with HTTPS. Then `PLOTGRES_PUBLIC_URL` is optional. You need it in these cases:

- **You use plain HTTP**, for example `http://localhost:8080` for a test. Without the setting, signing in fails with an explanation, because browsers do not send a protected cookie over plain HTTP. [When you add a proxy](reverse-proxy.md), change it to the `https://` address: with an `http://` address the session cookie is not protected.
- **A reverse proxy changes the `Host` header.** Without the setting, Plotgres can take requests of its own page for requests of another site and refuse them. Current browsers send another header that prevents this. Older ones do not.
- **Plotgres is below a path**, such as `https://example.com/analytics`.
- **People sign in through a [provider](sign-in.md)**, which sends them back to this address.
- **Plotgres sends email, or messages to Slack, Microsoft Teams or a webhook.** The links in them start with this address. Plotgres never takes it from a request, because whoever sends a request can write any address into it.

**With an `https://` address**, Plotgres sends the header `Strict-Transport-Security`. Browsers that opened it once then use only HTTPS for this host name for one year, on every port. Do not run something else with plain HTTP under the same name. Other names, also below this one, are not affected.

**The address can have a path**, such as `https://example.com/analytics` or `https://example.com/team/analytics`. Then all of Plotgres is below it, and every link, cookie and address to register has it. Anything else on the host gets 404 from Plotgres, except `/healthz` and `/readyz`, which answer at the root of the host too, and [two addresses](reverse-proxy.md#below-a-path) for applications that connect by signing in.

- Requests must arrive with the whole path: Plotgres takes it off itself. [Below a path](reverse-proxy.md#below-a-path) has examples for proxies.
- **Whatever else is on the host can act as the people who are signed in to Plotgres.** Read [what sharing a host means](security.md#other-applications-on-the-same-host) first.
- A path can have letters, digits, `-`, `_`, `.` and `~`, and several parts with single slashes between them. A slash at the end makes no difference. `/healthz` and `/readyz` are not possible.
- If you change the address later, everyone signs in again. Public links, embeds, the addresses that you registered at [providers](sign-in.md) and the addresses in programs need the new one. What somebody did not save, and the settings that only their browser knows, stay behind.

## Allowed hosts

Without `PLOTGRES_ALLOWED_HOSTS`, administrators can connect every database that Plotgres can reach. With it, only those that the setting lists: exact host names, addresses, and networks such as `10.0.0.0/8`. A listed name is trusted whatever address it leads to. The setting is about the databases that administrators enter, and about the address of an [import](import.md), not about the servers in `PLOTGRES_DATABASE_URL` and `PLOTGRES_SMTP_HOST`, which only you can choose, not about [sign-in providers](sign-in.md), and not about [Slack](#slack) and [Microsoft Teams](#microsoft-teams), whose hosts are fixed. The [webhooks](#webhooks) and the address of a [model](#ai-sql-assistant) that administrators enter have to follow it.

Two kinds of addresses are special:

- `0.0.0.0`, link-local and multicast addresses, and those where cloud providers keep credentials, are always refused.
- Other addresses that start with `0.` have to be listed. OrbStack gives such an address to `host.docker.internal`, which leads to your own computer. See [a database on the same machine](#a-database-on-the-same-machine). A network counts only if it is within `0.0.0.0/8`, so `0.0.0.0/0` is not enough.

With an [SSH tunnel](security.md#ssh-tunnels), both hosts have to be in the list. Plotgres does not learn which address the database has behind the tunnel, so the list needs its name, or the address itself if you enter one. A name that can be read as an address, such as `2852039166`, is refused there.

If an address is refused, the message tells administrators why and what helps.

## Email

With an SMTP server, Plotgres sends new users the link to choose a password, and people who forgot theirs can ask for a link at the sign-in. [Alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) can go to email addresses too. Without one, administrators hand over the links, and alerts and reports can go only to [Slack](#slack), [Microsoft Teams](#microsoft-teams) and [webhooks](#webhooks). While [passwords are turned off](sign-in.md#turn-off-passwords), new users get a message that says how to sign in, and no one gets a link to choose a password. Every provider of email has an SMTP server, so no particular one is needed.

Four settings are usually enough, besides the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_SMTP_HOST: "smtp.example.com"
      PLOTGRES_SMTP_USERNAME: "plotgres"
      PLOTGRES_SMTP_PASSWORD: ${PLOTGRES_SMTP_PASSWORD:?}
      PLOTGRES_SMTP_FROM: "Plotgres <plotgres@example.com>"
```

Then open **Settings** in Plotgres and send yourself a test. If it fails, the page says what the server answered. The page shows the settings without the password, and cannot change them. If one is wrong or missing, Plotgres does not start, and the log says why.

- **Encryption is required.** `starttls` is for servers that start without encryption and then switch, usually at port 587. If the server does not offer that, or someone on the way hides it, Plotgres sends nothing. `tls` is for servers that expect TLS from the start, usually at port 465. Both check the certificate. `disable` is only for a server on the same machine or network that needs no password: everyone on the way can read the links.
- **A private certificate authority** has to be known to Plotgres. Put its certificate into a folder, add the folder as a volume, as for [a setting that ends in `_FILE`](#add-or-change-a-setting), and set `SSL_CERT_DIR` to its path in the container. The public authorities stay trusted.
- **A message that cannot be sent** is tried again after 1, 5 and 15 minutes, then after 1 hour and every 3 hours, until shortly before a day is over. For a forgotten password the time is one hour, with an attempt at least every 15 minutes, and one at once if the person asks again. If the server says that it does not take the message or the recipient, there is no other attempt. **Settings** lists the messages of the last 30 days, with the reason if one was not sent.
- **Limits.** Each instance sends at most one message a second. A person gets at most 3 links for a forgotten password in an hour, however often someone asks. All of them work. Messages that did not arrive do not count, but after 10 attempts in an hour, asking again changes nothing until the hour is over. One address can ask 10 times, then it has to wait between requests.

Set `PLOTGRES_SMTP_ALLOWED_DOMAINS` if only addresses of your organization should get email. For everyone else, administrators can still hand over a link.

## Slack

Plotgres can send messages to channels of a Slack workspace. [Alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) use it. There are two ways, and you need one:

| | Incoming webhook | Bot token |
|---|---|---|
| Channels | One, chosen in Slack | A default one, and others that you list |
| In the app at [api.slack.com/apps](https://api.slack.com/apps) | **Incoming Webhooks**, then **Add New Webhook** | **OAuth & Permissions**, scope `chat:write`, then install it. The token starts with `xoxb-` |
| Before the first message | Nothing | Invite the app to each channel, or add the scope `chat:write.public` for public ones |

Set it up with environment variables, together with the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_SLACK_BOT_TOKEN: ${PLOTGRES_SLACK_BOT_TOKEN:?}
      PLOTGRES_SLACK_DEFAULT_CHANNEL: "#alerts"
      PLOTGRES_SLACK_CHANNELS: "#sales, C0123456789"
```

Or leave them out, and let an administrator connect Slack under **Settings**. The token or the address of the webhook is then stored in the database of Plotgres, encrypted with [the encryption key](security.md#the-encryption-key). The public address is needed there too. The environment variables win: while they are set, the page shows them without the secret, and nothing can be changed there.

Then send a test under **Settings**. If it fails, the page says what Slack answered.

- **Private channels** need their ID, which is at the end of the details of the channel in Slack, and the app has to be in them. A name works for public channels.
- **Token rotation** must be off in the Slack app. Plotgres cannot renew tokens that expire, which start with `xoxe`.
- **Only the listed channels** get messages. A message that waits is not sent if its channel is removed from the list.
- **Values from your databases stay text.** They cannot mention people or channels, and cannot become links.
- **Requests go only to `slack.com` and `hooks.slack.com`**, at port 443. `PLOTGRES_ALLOWED_HOSTS` does not need to list them. A proxy for outgoing requests is not supported, and neither is GovSlack.
- **When Slack asks for a pause**, all messages to Slack wait at least that long. After other errors that can pass, they are tried again as [email](#email) is. If the token was revoked, or the channel was archived or removed, there is no other attempt. **Settings** lists the message with the reason, and its owner gets an email if email is set up, at most once a day for each channel.
- **A message can arrive twice**, if Slack took it but its answer got lost.

## Microsoft Teams

[Alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) can go to channels and chats of Teams. Microsoft turned off the older connectors, with addresses at `webhook.office.com`, in [May 2026](https://devblogs.microsoft.com/microsoft365dev/retirement-of-office-365-connectors-within-microsoft-teams/). What works now is a workflow, which gets a message from Plotgres and posts it.

In Teams, once for each channel:

1. Open **More options (…)** beside the channel, and choose **Workflows**.
2. Choose the template **Send webhook alerts to a channel**. The others, for specific people or for people in your organization, ask for a sign-in that Plotgres cannot do.
3. Choose the team and the channel, save, and copy the address. It looks like `https://….environment.api.powerplatform.com/powerautomate/…&sig=…`.
4. Add a second owner to the workflow. It belongs to the person who made it, and can stop when that person leaves.

Your organization has to allow the app **Workflows** in the admin center of Teams. [Microsoft](https://support.microsoft.com/en-us/office/create-incoming-webhooks-with-workflows-for-microsoft-teams-8ae491c7-0394-4861-ba59-055e33f75498) says that these templates need no premium licence.

Then add the address under **Settings**, with a name that people choose, or set it with environment variables, together with the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_TEAMS_WEBHOOKS: ${PLOTGRES_TEAMS_WEBHOOKS:?}
```

- **The address is a secret**: whoever has it can post in the channel. In the settings it is stored encrypted with [the encryption key](security.md#the-encryption-key), and nothing shows it again. The environment variables win, as for Slack.
- **“Sent” means that the workflow took the message.** It answers before it posts, so Plotgres does not learn whether that worked. The history of the workflow in Power Automate shows it.
- **Values from your databases stay text.** They cannot mention people or become links.
- **A message has at most 28 KB** there. Cards of a report that do not fit are counted, and tables have at most 10 rows and 4 columns.
- **Requests go only to hosts below `api.powerplatform.com`**, at port 443. `PLOTGRES_ALLOWED_HOSTS` does not need to list them. The clouds for governments and China have other hosts and are not supported.
- **Attempts** are those of [webhooks](webhooks.md#answers-and-attempts). If there is no other one, the owner of the alert or report gets an email if email is set up, at most once a day for each name.

## Webhooks

Any other program can get alerts and reports as JSON. [Webhooks](webhooks.md) describes the requests, and how the program checks that they come from Plotgres.

Add the address under **Settings**. Plotgres then makes a signing secret and shows it once. Or set both with environment variables, together with the [public address](#the-public-address). The names have to be the same, and `echo whsec_$(openssl rand -base64 32)` makes a secret:

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_WEBHOOKS: ${PLOTGRES_WEBHOOKS:?}
      PLOTGRES_WEBHOOK_SECRETS: ${PLOTGRES_WEBHOOK_SECRETS:?}
```

- **HTTPS is required**, with a certificate that is valid for the host. For an authority of your own, mount its certificate and set `SSL_CERT_DIR` to its folder.
- **The address follows the [allowed hosts](#allowed-hosts)** each time that something is sent, whatever its name leads to then. Without a list, that includes private networks. The hosts in `PLOTGRES_WEBHOOKS` count as listed. Redirects are not followed, and a proxy for outgoing requests is not supported.
- **Addresses are secrets**, because many contain a key. Nothing shows them again: not the settings, the list of messages, the log or an error.
- **A comma inside an address** has to be written as `%2C` in the variable.
- **To change a signing secret**, choose **Change** beside the name. The earlier one ends at once.
- **Everyone who can make an alert or a report** can choose from the names.

<a id="help-with-sql"></a>

## AI SQL assistant

*A language model of your choice helps to write SQL.*

A language model can [help people who write SQL](daily-use.md#ai-sql-assistant): it proposes SQL for what they describe, and explains or corrects theirs. It is off, and nothing is sent, until two decisions were made:

1. **Which model.** Set it with environment variables, or let an administrator do it under **Settings**.
2. **Which databases.** An administrator allows it for each connection, under **More rules** in its settings. [What is sent](security.md#what-the-ai-sql-assistant-sends) is the names, types, keys and comments of its tables, never rows.

A service of Anthropic:

```yaml
      PLOTGRES_SQL_HELP_PROVIDER: anthropic
      PLOTGRES_SQL_HELP_MODEL: claude-opus-5-6
      PLOTGRES_SQL_HELP_KEY: ${PLOTGRES_SQL_HELP_KEY:?}
```

A model on a server of your own, so that nothing leaves your network. Programs such as Ollama, vLLM and llama.cpp have this interface, and so do most services:

```yaml
      PLOTGRES_SQL_HELP_PROVIDER: chat_completions
      PLOTGRES_SQL_HELP_URL: http://models.internal:11434/v1
      PLOTGRES_SQL_HELP_MODEL: qwen3-coder:30b
```

Then press **Test connection** under **Settings**. It asks the model for one word, and sends nothing of any database. The test waits for at most 50 seconds, so a model that has to be loaded first can need a second one.

- **The environment variables win.** While they are set, the page shows them without the key, and nothing can be changed there. A key that an administrator enters is stored encrypted with [the encryption key](security.md#the-encryption-key). Another address needs the key again.
- **An address without HTTPS** works only in the environment variables, where its host also counts as an [allowed host](#allowed-hosts). Use it only in a network that you trust: the key and the schema are not encrypted on the way. An address that an administrator enters needs HTTPS with a valid certificate, and follows the allowed hosts. Redirects are not followed, and a proxy for outgoing requests is not supported.
- **The size** has to fit the model. 40 kB are about 10,000 to 15,000 tokens. Some programs for models of your own read less unless you tell them, and leave the rest out without an error. Ollama has the setting `num_ctx` for that.
- **The costs** are between you and the provider. The limits count requests, also those that failed or were stopped, in all instances together. **Settings** shows how many there were in the last 30 days, or as long as [the history](#history-and-audit-log) is kept, and how many tokens the model counted.
- **A slow model**: a reverse proxy does not end the wait, because Plotgres sends a sign of life every 10 seconds.

## Trusted proxies

Set `PLOTGRES_TRUSTED_PROXIES` when a reverse proxy is in front of Plotgres, and only then. [Behind a reverse proxy](reverse-proxy.md) explains why and shows a complete example.

## History and audit log

Plotgres stores every query that runs, with who ran it, and what people do: who signed in, who changed users, access or connections, who started an export or deleted something. Administrators see both under **Activity**. Old entries are deleted once an hour, also after Plotgres was stopped for a while.

- **The history** is kept for 90 days, and has at most 500,000 queries. 500,000 queries of 400 characters take about 400 MB in the database of Plotgres. Whichever limit is stricter counts. The SQL of all queries together can take 2,000 bytes for each query of the second limit, so 1 GB by default. If long queries need more, the oldest ones are deleted earlier. Between two rounds of deleting, the history can grow beyond its limits.
- **Everybody who asked is in it**, even if several people [shared one query](security.md#who-runs-a-query-that-several-people-ask-for). Then each has an entry of their own, although the database ran it once. So the list of the slowest queries can show the same one once for each of them.
- **Dashboards that refresh by themselves** can fill a fifth of the history, so they do not push the queries of people out of it. A dashboard with 20 cards that refreshes every 10 seconds writes 172,800 a day, and with the default the newest 100,000 stay. These entries name the question and its version, and have no SQL. The same limit applies to visitors with [public links](sharing.md), and to lists of values, each counted separately.
- **The audit log** is kept for a year, because people often ask only months later who changed something. It has no limit on its size, except that only the newest 100,000 failed sign-ins stay: strangers can cause those.
- Runs of [schedules](adr/0011-scheduled-jobs.md), checks of [alerts](daily-use.md#alerts) and runs of [reports](daily-use.md#reports) have the same limits as the history, each counted separately. 20 alerts that are checked every 5 minutes write 5,760 of the first two a day.
- To keep days practically for ever, set 36500, which is 100 years. 0 is refused.
- PostgreSQL uses the space of deleted entries for new ones. It does not give it back to the disk by itself.

## Stored results

The last result of each question [with a schedule](daily-use.md#schedules) is stored in the database of Plotgres, encrypted with [the encryption key](security.md#stored-results). Old ones are deleted by themselves:

- **One result** can have 10 MB. It is compressed, so that is often 30 to 50 MB of data. The limits of the connection for rows and size apply before. A larger result is not stored: the question then runs for each person, and the run of the schedule says why.
- **All results together** can have 1,000 MB. When a new one does not fit, the oldest are deleted. The limit for one result cannot be higher than this one. PostgreSQL can need up to twice as much space on the disk if results are replaced often.
- **After 35 days** a result is deleted, for example that of a schedule that is paused. With fewer than 31, the result of a monthly schedule can be gone before the next run.
- **One person** can have 50 scheduled questions. An administrator can give someone more than that.

To allow no stored results at all, turn them off in each connection, under **Access**.

## Due work

Schedules, alerts and reports run at certain times, messages are sent again if that failed, and old records are deleted. Plotgres does all of this by itself while it runs, and there is nothing to set. Some hosts stop a program between two requests, though. `PLOTGRES_DUE_WORK` is for these:

| Value | Who does it |
|---|---|
| `background` | Plotgres itself. This is the default, and right for a container |
| `route` | Plotgres, but only when something calls it, such as cron |
| `off` | Nobody. Plotgres refuses new schedules, alerts and reports, and says why. Old records are deleted, and the [rights of database users](security.md#check-what-the-role-can-do) checked, when it starts |

With `route`, also set `PLOTGRES_CRON_SECRET`. Then call this address regularly. This line for cron does it every 5 minutes:

```text
*/5 * * * * curl --silent --show-error --fail --max-time 60 --header "Authorization: Bearer $(cat /etc/plotgres-cron-secret)" https://plotgres.example.com/api/due-work
```

The answer only has numbers:

```json
{"succeeded":3,"failed":0,"interrupted":0,"messages_sent":2,"still_due":0}
```

- **Nothing runs more often than you call.** A schedule for every 5 minutes runs once a day if you call once a day. The forms for schedules, alerts and reports say so, and administrators see under **Activity**, **Schedules** when the last call was, and since when something is due.
- **If nobody called for a while**, each schedule runs once, for the latest time that it missed, as after a container was off. There is no flood of messages.
- **A call ends in time**, after `PLOTGRES_CRON_SECONDS` at the latest. Set this below the limit of your host, and of whatever calls. Questions begin in the first half. One that still runs after about two thirds is stopped, counts as `interrupted`, and starts again with the next call. So a question that takes longer than that never ends. The rest is for messages: one can take a fifth of the time, at most 45 seconds, and none is cut off because the call ends.
- **You can call twice at once**, or beside a container with the same database. Nothing runs twice. In one call, each schedule runs at most once, even if its next time comes while the call goes on.
- **If the host ends the process in the middle**, the next call after two minutes tries again what was running. As after a crash of the container, a message can arrive twice in rare cases.
- **Messages about accounts do not wait for a call**: an invitation, or the link for a forgotten password. If one cannot be sent at once, Plotgres tries again while the process runs, and with the next call.
- **Every other message** that could not be sent is tried again with the next call, but only for 24 hours. If you call once a day, that can be too late.
- **The secret** works only in the header `Authorization`, never in the address, because servers log addresses. A wrong one gets 401 and counts as a failed attempt. Without `route`, the address answers 404.

With GitHub Actions, put the secret into the secrets of the repository. GitHub can start a workflow minutes late:

```yaml
on:
  schedule: [{ cron: "*/15 * * * *" }]
jobs:
  due-work:
    runs-on: ubuntu-latest
    steps:
      - run: |
          curl --silent --show-error --fail --max-time 60 --header "Authorization: Bearer $SECRET" https://plotgres.example.com/api/due-work
        env:
          SECRET: ${{ secrets.PLOTGRES_CRON_SECRET }}
```

[Serverless hosts](node.md#serverless-hosts) has an example for Vercel.

## Maps

[Maps](daily-use.md#maps) have the coastlines and borders of the world, which come with Plotgres. Nothing is loaded from anybody else. A [map of regions](daily-use.md#maps-of-regions) always has only the countries. On other maps, for streets and names, enter a server for the pictures of a map, which are called tiles:

```sh
PLOTGRES_MAP_TILES_URL=https://tiles.example.com/{z}/{x}/{y}.png
PLOTGRES_MAP_ATTRIBUTION=© OpenStreetMap contributors https://www.openstreetmap.org/copyright
```

- **The browsers of everybody who sees a map ask this server**, also those of visitors with a public link or on [other sites](embedding.md). So it learns their addresses and which places they look at. A server of your own, for example with [your own tiles of OpenStreetMap](https://switch2osm.org/serving-tiles/), keeps that to yourself.
- **Do not use `tile.openstreetmap.org`.** It is [not meant for this](https://operations.osmfoundation.org/policies/tiles/), and refuses pages that do not say where they come from, as those of Plotgres.
- **The address is not secret** among those who see maps. Everybody who is signed in and every visitor whose public link or token works can read it, with a key that is in it. Others are not told the path and the key. The host is no secret at all: it is in the content security policy of every page, also of the one for signing in. Browsers do not tell the server which page asks, so a key that is bound to a website does not work.
- The address needs `{z}`, `{x}` and `{y}`, and can have `{r}` for sharper pictures. They have to be images of 256 pixels in the usual projection of web maps, not vector tiles. The host cannot have a placeholder.
- The attribution names the makers, as the licence of the map asks. An address in it becomes a link on the words before it.
- Plotgres adds this one host to the images that its pages may load.

## Logs

Plotgres writes its log to standard error, one JSON object on each line. Only the reason why it could not start is plain text. Docker collects it: `docker compose logs plotgres`. Entries about a request have its `request_id`. An error on the screen shows the same one, so you can find what happened. The log has no passwords, session tokens or query strings, and no SQL, parameters or results of queries. If a connection fails, it can have the host, the database and the name of the database user. The [setup token](installation.md#create-the-administrator) is the exception: while there is no user, it is printed at each start, at every log level.
