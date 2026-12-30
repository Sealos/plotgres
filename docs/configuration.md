# Configuration

<!--
title: Configuration: every environment variable of Plotgres
description: Every environment variable of Plotgres with its default, and how to set up the database, public address, email, Slack, Teams, webhooks and limits.
-->

Plotgres is configured with environment variables, which it reads when it starts. There is no configuration file. See [how to add or change a setting](#add-or-change-a-setting) for Compose, `docker run` and Kubernetes.

Only the address of the database and the encryption key are required. If one of them is missing, or any setting is invalid, Plotgres refuses to start and logs all the problems, without printing secrets.

## All settings

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_DATABASE_URL` | required | [Address of the database](#the-database-address) where Plotgres keeps its own data. PostgreSQL 14 or later |
| `PLOTGRES_DATABASE_SCHEMA` | `plotgres` | [Schema](#the-schema) in that database for the tables of Plotgres |
| `PLOTGRES_DATABASE_CONNECTIONS` | 20 | Maximum number of [connections](#connections-to-the-database-of-plotgres) to that database |
| `PLOTGRES_ENCRYPTION_KEY` | required, or the file | 32 bytes in base64. Create it with `openssl rand -base64 32` |
| `PLOTGRES_ENCRYPTION_KEY_FILE` | none | Path of a file that contains the key. Set this or the variable above, not both |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` | none | Comma-separated old keys that can still decrypt data after you [replaced the encryption key](security.md#replace-the-key) |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Path of a file that contains the old keys. Set this or the variable above, not both |
| `PLOTGRES_ALLOWED_HOSTS` | every host | Comma-separated host names, addresses and networks that Plotgres may connect to, for example `db.example.com, 10.0.0.0/8`. `0.0.0.0`, link-local and cloud metadata addresses are refused even if listed. See [allowed hosts](#allowed-hosts) |
| `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres, for example `https://plotgres.example.com` or `https://example.com/analytics`. See [the public address](#the-public-address) |
| `PLOTGRES_TRUSTED_PROXIES` | none | Comma-separated addresses or networks of your reverse proxies, for example `10.0.0.5, 172.30.0.0/24` |
| `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Address and port to listen on. Leave it as it is in a container |
| `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Maximum number of rows in one export, as CSV or to Excel |
| `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Maximum size of the data in one export |
| `PLOTGRES_HISTORY_DAYS` | 90 | How many days the [query history](#history-and-audit-log) is kept |
| `PLOTGRES_HISTORY_MAX_ROWS` | 500000 | Maximum number of queries in the history. The oldest are deleted first |
| `PLOTGRES_AUDIT_DAYS` | 365 | How many days the [audit log](#history-and-audit-log) is kept |
| `PLOTGRES_VERSION_DAYS` | 365 | How many days an [earlier version](daily-use.md#version-history) of a question or dashboard is kept after it was replaced |
| `PLOTGRES_VERSION_MAX_COUNT` | 100 | Maximum number of earlier versions of each question and dashboard. If you lower it, the oldest ones are deleted the next time the question or dashboard is saved |
| `PLOTGRES_SECRETS_DIRECTORY` | none | Full path of a directory with secrets that [connection files](files.md#secrets) can refer to |
| `PLOTGRES_RESULT_MAX_MEGABYTES` | 10 | Maximum size of one [stored result](#stored-results), after compression |
| `PLOTGRES_RESULT_TOTAL_MEGABYTES` | 1000 | Maximum size of all stored results together. The oldest are deleted first |
| `PLOTGRES_RESULT_DAYS` | 35 | How many days a stored result is kept, unless a newer one replaces it |
| `PLOTGRES_SCHEDULES_PER_USER` | 50 | How many scheduled questions one person can have |
| `PLOTGRES_ALERTS_PER_USER` | 20 | How many [alerts](daily-use.md#alerts) one person can have |
| `PLOTGRES_REPORTS_PER_USER` | 20 | How many [reports](daily-use.md#reports) one person can have |
| `PLOTGRES_MAP_TILES_URL` | none | Tile server for the background of [maps](#maps), for example `https://tiles.example.com/{z}/{x}/{y}.png` |
| `PLOTGRES_MAP_ATTRIBUTION` | none | Credit for the makers of the tiles, as their licence requires. Required with the variable above |
| `PLOTGRES_PUBLIC_LINKS` | an administrator decides, off at first | `true` allows [public links](sharing.md) to dashboards, for people without an account. `false` forbids them and disables existing ones |
| `PLOTGRES_SIGNED_EMBEDDING` | an administrator decides, off at first | `true` allows other sites to embed dashboards [with tokens that they sign](embedding.md), so that each visitor sees only their own rows. `false` forbids it and disables existing embeds |
| `PLOTGRES_EMBED_ORIGINS` | an administrator decides, none at first | Comma-separated sites that may show public links and embedded dashboards in a frame, for example `https://intranet.example.com, https://www.example.com:8443`. At most 50. Paths, `*`, IPv6 addresses and hosts with an underscore are not accepted. `none` forbids all sites |
| `PLOTGRES_API_TOKENS` | an administrator decides, off at first | `true` allows access tokens, which [programs need to use the API](public-api.md). `false` forbids them and disables existing ones |
| `PLOTGRES_API_TOKEN_MAX_DAYS` | an administrator decides, 90 at first | Longest lifetime of a new token in days, from 1 to 3650 |
| `PLOTGRES_API_TOKEN_SIGN_IN_DAYS` | an administrator decides, 30 at first | After how many days without a sign-in, from 0 to 3650, [the tokens of people who have no password, or who get a role or access from a group,](public-api.md#when-people-leave) pause. With 0, they pause only if you set [a shorter time for groups](sign-in.md#when-changes-apply). **The tokens of people who leave then work until they expire**, or until you deactivate the person in Plotgres |
| `PLOTGRES_MCP` | an administrator decides, off at first | `true` allows [the MCP server](public-api.md#the-mcp-server), through which AI applications read data with an access token. Access tokens must be allowed too. `false` forbids it |
| `PLOTGRES_MCP_APPLICATION_HOSTS` | an administrator decides, none at first | Comma-separated hosts whose applications people can [connect to the MCP server by signing in](public-api.md#connect-by-signing-in), for example `claude.ai, vscode.dev`. At most 50. A host can have a port, such as `app.example.com:8443`, but no `https://`, path or `*`. Requires `PLOTGRES_PUBLIC_URL` with `https://`, access tokens and the MCP server. `none` forbids all hosts |
| `PLOTGRES_PASSWORD_SIGN_IN` | `true` | `false` [turns off passwords](sign-in.md#turn-off-passwords). Requires one of the providers below |
| `PLOTGRES_REQUIRE_SECOND_FACTOR` | an administrator decides, off at first | `true` requires [two-factor authentication](security.md#two-factor-authentication-2fa) from everyone who signs in with a password. `false` asks only those who set it up |
| `PLOTGRES_SMTP_HOST` | none | Host name of the SMTP server for [email](#email), without a port. If it isn't set, Plotgres sends no email |
| `PLOTGRES_SMTP_PORT` | 587 | Port of the SMTP server. The default is 465 with `PLOTGRES_SMTP_TLS=tls`, and 25 with `disable` |
| `PLOTGRES_SMTP_TLS` | `starttls` | `starttls`, `tls` or `disable`. See [email](#email) |
| `PLOTGRES_SMTP_USERNAME` | none | User name for the SMTP server, if it needs one |
| `PLOTGRES_SMTP_PASSWORD` | none | Password for the SMTP server |
| `PLOTGRES_SMTP_PASSWORD_FILE` | none | Path of a file that contains the password. Set this or the variable above, not both |
| `PLOTGRES_SMTP_FROM` | required with a host | Sender of the emails, for example `Plotgres <plotgres@example.com>` |
| `PLOTGRES_SMTP_ALLOWED_DOMAINS` | every domain | Comma-separated domains that email may be sent to, for example `example.com, example.org`. List subdomains separately |
| `PLOTGRES_SLACK_WEBHOOK_URL` | none | Address of an incoming webhook in [Slack](#slack), for one channel |
| `PLOTGRES_SLACK_WEBHOOK_URL_FILE` | none | Path of a file that contains the address. Set this or the variable above, not both |
| `PLOTGRES_SLACK_BOT_TOKEN` | none | Bot token of a Slack app, for several channels. Set this or a webhook, not both |
| `PLOTGRES_SLACK_BOT_TOKEN_FILE` | none | Path of a file that contains the token. Set this or the variable above, not both |
| `PLOTGRES_SLACK_DEFAULT_CHANNEL` | required with a token | Channel that is suggested first: a name such as `#alerts`, or an ID such as `C0123456789` |
| `PLOTGRES_SLACK_CHANNELS` | only the default one | Comma-separated names or IDs of other channels that people can choose |
| `PLOTGRES_TEAMS_WEBHOOKS` | none | Names and addresses of workflows in [Microsoft Teams](#microsoft-teams): `Sales=https://…, Stock=https://…`, or one per line |
| `PLOTGRES_TEAMS_WEBHOOKS_FILE` | none | Path of a file that contains the list. Set this or the variable above, not both |
| `PLOTGRES_WEBHOOKS` | none | Names and addresses of [webhooks](#webhooks), in the same format |
| `PLOTGRES_WEBHOOKS_FILE` | none | Path of a file that contains the list. Set this or the variable above, not both |
| `PLOTGRES_WEBHOOK_SECRETS` | required with webhooks | Signing secret for each name in the list: `Stock=whsec_…` |
| `PLOTGRES_WEBHOOK_SECRETS_FILE` | none | Path of a file that contains the secrets. Set this or the variable above, not both |
| `PLOTGRES_SQL_HELP_PROVIDER` | none | Turns on the [AI SQL assistant](#ai-sql-assistant). `anthropic`, or `chat_completions` for most other services and for your own server |
| `PLOTGRES_SQL_HELP_URL` | `https://api.anthropic.com` for `anthropic` | Base address of the model: the part before `/chat/completions` or `/v1/messages`. Required with `chat_completions` |
| `PLOTGRES_SQL_HELP_MODEL` | required with a provider | Name of the model, as the provider writes it |
| `PLOTGRES_SQL_HELP_KEY` | none | API key for the model. Required with `anthropic` |
| `PLOTGRES_SQL_HELP_KEY_FILE` | none | Path of a file that contains the key. Set this or the variable above, not both |
| `PLOTGRES_SQL_HELP_PER_USER` | 30 | How many requests one person can send to the model per hour |
| `PLOTGRES_SQL_HELP_TOTAL` | 1000 | How many requests all people together can send per day |
| `PLOTGRES_SQL_HELP_MAX_KILOBYTES` | 40 | Maximum size of one request, from 1 to 1000. The schema of a large database is cut to fit |
| `PLOTGRES_SQL_HELP_TIMEOUT_SECONDS` | 120 | How many seconds an answer can take, from 1 to 900 |
| `PLOTGRES_DUE_WORK` | `background` | Who runs schedules, alerts and reports: `background` for Plotgres itself, `route` for [an external caller such as cron](#due-work), or `off` for nobody |
| `PLOTGRES_CRON_SECRET` | required with `route`, or the file | The secret that a caller of the route sends, at least 16 characters. Create one with `openssl rand -hex 32` |
| `PLOTGRES_CRON_SECRET_FILE` | none | Path of a file that contains the secret. Set either this or the variable above, not both |
| `PLOTGRES_CRON_SECONDS` | 50 | How many seconds one call of the route can take, from 15 to 3600 |

| `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

### Sign-in providers

All of these are optional, and [Sign-in providers](sign-in.md) explains them step by step. Once you set any variable of a provider, the ones marked as required must be set too, and so must `PLOTGRES_PUBLIC_URL`.

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_OIDC_ISSUER` | required | Issuer URL of any OpenID Connect provider, for example `https://login.example.com/realms/example` |
| `PLOTGRES_OIDC_CLIENT_ID` | required | Client ID |
| `PLOTGRES_OIDC_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_OIDC_CLIENT_SECRET_FILE` | none | Path of a file that contains the secret. Set this or the variable above, not both |
| `PLOTGRES_OIDC_NAME` | `single sign-on` | Name on the button, after "Sign in with" |
| `PLOTGRES_OIDC_ALLOWED_DOMAINS` | everyone | Comma-separated domains. Only people with a verified email address in one of them can sign in |
| `PLOTGRES_OIDC_DEFAULT_ROLE` | none | Role for people who sign in for the first time: `viewer` or `editor`. Without it, only people whom an administrator added can sign in. Requires the allowed domains |
| `PLOTGRES_OIDC_GROUPS_CLAIM` | none | Claim with [the groups](sign-in.md#groups) of a person, such as `groups`, or `/realm_access/roles` for a nested one. Without it, groups are not read |
| `PLOTGRES_OIDC_GROUPS_SCOPE` | none | Extra scope that the provider needs to send groups. Dex, for example, needs `groups` |
| `PLOTGRES_OIDC_VIEWER_GROUPS` | none | Names of the groups whose members become viewers, separated by semicolons. This variable and the next three require `PLOTGRES_OIDC_GROUPS_CLAIM` |
| `PLOTGRES_OIDC_EDITOR_GROUPS` | none | The same for editors |
| `PLOTGRES_OIDC_ADMINISTRATOR_GROUPS` | none | The same for administrators. Requires the next variable |
| `PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides who is an administrator](sign-in.md#administrators-from-groups) |
| `PLOTGRES_GOOGLE_CLIENT_ID` | required | Client ID from the Google Cloud console |
| `PLOTGRES_GOOGLE_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_GOOGLE_CLIENT_SECRET_FILE` | none | Path of a file that contains the secret. Set this or the variable above, not both |
| `PLOTGRES_GOOGLE_ALLOWED_DOMAINS` | everyone | Comma-separated Google Workspace domains. Only accounts of these organizations can sign in |
| `PLOTGRES_GOOGLE_DEFAULT_ROLE` | none | Role for people who sign in for the first time: `viewer` or `editor`. Without it, only people whom an administrator added can sign in. Requires the allowed domains |
| `PLOTGRES_MICROSOFT_CLIENT_ID` | required | Application (client) ID from Microsoft Entra |
| `PLOTGRES_MICROSOFT_CLIENT_SECRET` | required, or the file | Client secret |
| `PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE` | none | Path of a file that contains the secret. Set this or the variable above, not both |
| `PLOTGRES_MICROSOFT_TENANTS` | required | Comma-separated directory (tenant) IDs whose people can sign in. Use `consumers` for personal accounts |
| `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` | everyone in the tenants | Comma-separated domains. Only people with a verified email address in one of them can sign in, and the address connects them to their account. [Set it if the directory has guests](sign-in.md#microsoft) |
| `PLOTGRES_MICROSOFT_DEFAULT_ROLE` | none | Role for people who sign in for the first time: `viewer` or `editor`. Without it, only people whom an administrator added can sign in |
| `PLOTGRES_MICROSOFT_GROUPS_CLAIM` | none | Claim with [the groups](sign-in.md#groups) of a person: `groups` or `roles`. Without it, groups are not read |
| `PLOTGRES_MICROSOFT_VIEWER_GROUPS` | none | Object IDs of the groups whose members become viewers, separated by semicolons. With the claim `roles`, enter the **Value** of each app role instead. This variable and the next three require `PLOTGRES_MICROSOFT_GROUPS_CLAIM` |
| `PLOTGRES_MICROSOFT_EDITOR_GROUPS` | none | The same for editors |
| `PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS` | none | The same for administrators. Requires the next variable |
| `PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides who is an administrator](sign-in.md#administrators-from-groups) |
| `PLOTGRES_SAML_METADATA_URL` | required, or the file | Address of the metadata of your [SAML](sign-in.md#saml) provider. Plotgres reads it again every hour |
| `PLOTGRES_SAML_METADATA_FILE` | none | Path of a file with the metadata. Set this or the variable above, not both |
| `PLOTGRES_SAML_ENTITY_ID` | address of the metadata of Plotgres | Entity ID of Plotgres at the provider: an address or another URI |
| `PLOTGRES_SAML_NAME` | `single sign-on` | Name on the button, after "Sign in with" |
| `PLOTGRES_SAML_EMAIL_ATTRIBUTE` | `email` | Attribute with the email address |
| `PLOTGRES_SAML_NAME_ATTRIBUTE` | `name` | Attribute with the name of the person |
| `PLOTGRES_SAML_ID_ATTRIBUTE` | none | Attribute with an ID that never changes and is never given to someone else. Without it, Plotgres recognizes people by their [persistent NameID](sign-in.md#who-someone-is) |
| `PLOTGRES_SAML_ALLOWED_DOMAINS` | everyone | Comma-separated domains. Only people with an email address in one of them can sign in |
| `PLOTGRES_SAML_DEFAULT_ROLE` | none | Role for people who sign in for the first time: `viewer` or `editor`. Without it, only people whom an administrator added can sign in. Requires the allowed domains |
| `PLOTGRES_SAML_GROUPS_ATTRIBUTE` | none | Attribute with [the groups](sign-in.md#groups) of a person. Without it, groups are not read |
| `PLOTGRES_SAML_VIEWER_GROUPS` | none | Names of the groups whose members become viewers, separated by semicolons. This variable and the next three require `PLOTGRES_SAML_GROUPS_ATTRIBUTE` |
| `PLOTGRES_SAML_EDITOR_GROUPS` | none | The same for editors |
| `PLOTGRES_SAML_ADMINISTRATOR_GROUPS` | none | The same for administrators. Requires the next variable |
| `PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS` | `false` | `true` lets groups make people administrators, here and in the app. [Whoever manages the groups then decides who is an administrator](sign-in.md#administrators-from-groups) |

Query limits, such as the timeout and the row limit, aren't environment variables. An administrator sets them for each connection in Plotgres.

## Add or change a setting

After a change, recreate the container, because a restart keeps the old values. Your data is in PostgreSQL and isn't affected. On Kubernetes, use the [values of the chart](kubernetes.md#settings). If you [run Plotgres without Docker](installation.md#install-the-service), edit `/etc/plotgres/plotgres.env` and restart the service.

**With Compose**, add a line under `environment:` of the service `plotgres` in `compose.yaml`, with the value in quotes:

```yaml
    environment:
      # ... the lines that are already there
      PLOTGRES_LOG_LEVEL: "debug"
```

Then run `docker compose up --detach --wait`.

Compose passes on only what is listed under `environment:`, so a line in `.env` alone has no effect. Keep secrets in `.env` and refer to them from `compose.yaml`. For example, put `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS=...` in `.env`, and this in `compose.yaml`:

```yaml
      PLOTGRES_PREVIOUS_ENCRYPTION_KEYS: ${PLOTGRES_PREVIOUS_ENCRYPTION_KEYS:?}
```

**With `docker run`**, add a line to `plotgres.env`, without quotes:

```text
PLOTGRES_LOG_LEVEL=debug
```

Then remove the container with `docker rm --force plotgres`, and run your [`docker run` command](installation.md#with-a-postgresql-you-already-have) again.

**For a setting that ends in `_FILE`**, mount the file into the container as read-only: `volumes: ["./key:/run/key:ro"]` in the service `plotgres`, or `--volume "$PWD/key:/run/key:ro"` with `docker run`. The value of the setting is then `/run/key`. The container runs as user 65532, who needs permission to read the file; on Linux, run `sudo chown 65532 key`. Remove the same setting without `_FILE` if you had set it.

## A database on the same machine

Inside a container, `localhost` is the container itself. To reach a PostgreSQL that runs on the same machine but outside your Compose file, use the host `host.docker.internal`. What else you need depends on how you run Docker:

- On **Docker Desktop**, nothing. The name works as it is.
- On **Linux**, you have to define the name. With Compose, add this line to the service `plotgres` in `compose.yaml`, next to `ports:`, and run `docker compose up --detach --wait`:

  ```yaml
      extra_hosts: ["host.docker.internal:host-gateway"]
  ```

  With `docker run`, add `--add-host host.docker.internal:host-gateway` to the command.

  PostgreSQL must also accept connections from Docker. `listen_addresses` has to include the address of the Docker bridge, usually `172.17.0.1`, and `pg_hba.conf` needs a line for the container's network, for example `host shop plotgres_reader 172.18.0.0/16 scram-sha-256`. If this is for `PLOTGRES_DATABASE_URL`, write the name and user of that database instead. This prints the network that `docker run` uses, even before Plotgres runs:

  ```sh
  docker network inspect --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' bridge
  ```

  With Compose, run `docker compose up --detach` first to create the network. It doesn't matter if Plotgres fails to start at this point. Find the network with `docker network ls`: its name is a simplified form of your folder's name and ends in `_default`. Use it instead of `bridge` in the command above. If you pass `--network` to `docker run`, use the name of that network.

  Restart PostgreSQL after these changes, and make sure that no firewall blocks the connection.
- On **OrbStack**, [set](#add-or-change-a-setting) `PLOTGRES_ALLOWED_HOSTS` to `host.docker.internal`, because the name resolves to an address that Plotgres otherwise refuses. You need this for the databases that you connect in Plotgres, but not for `PLOTGRES_DATABASE_URL`. Plotgres then connects only to the hosts in that list, so include your other databases too: `host.docker.internal, db.example.com`. If you use the [example database](getting-started.md#the-example), add its host `postgres` too.

## The database address

`PLOTGRES_DATABASE_URL` looks like this:

```text
postgres://user:password@host:5432/database?sslmode=verify-full
```

It points to the database where Plotgres keeps its own data. The databases that you want to analyse are connected later, in the app, with [a read-only role](security.md#a-read-only-role-for-your-data).

Special characters in the password must be percent-encoded: `@` becomes `%40`, and `%` becomes `%25`. A password from `openssl rand -hex 24` has none. For any other password, run this command, type or paste the password, and press Enter:

```sh
head -n 1 | tr -d '\n' | od -An -v -tx1 | tr -d ' \n' | sed 's/../%&/g'; echo
```

It encodes every character, which is longer than necessary but always valid, and it keeps the password out of your shell history.

`sslmode` sets how the connection is protected:

| Value | Encrypted | Checks the certificate |
|---|---|---|
| `verify-full` | yes | yes, including that it belongs to this host |
| `require` | yes | no |
| `disable` | no | no |

Always set `sslmode`. Without it, Plotgres tries encryption first and silently falls back to an unencrypted connection if the server doesn't support it.

The image contains the public certificate authorities. If your server uses a private one, mount its certificate in the same way as the file for [a setting that ends in `_FILE`](#add-or-change-a-setting), and add its path to the URL: `&sslrootcert=/run/ca.pem`.

## Connections to the database of Plotgres

Plotgres opens up to 20 connections to its own database as it needs them, and closes those that have been idle for 5 minutes. The databases that you analyse have [a separate limit](security.md#what-plotgres-does) for each connection. Each page and card needs only a few short queries to Plotgres's own database, so 20 connections are enough for hundreds of people, even on a server with one CPU.

Change the number with `PLOTGRES_DATABASE_CONNECTIONS`, from 1 to 1,000. You can set `pool_max_conns` in `PLOTGRES_DATABASE_URL` instead, but not both.

- Raise it if the database is far away and pages get slow when many people are active. PostgreSQL allows 100 connections in total by default. Count every instance of Plotgres, plus one more during an update.
- Lower it, for example to 8, if the database is on the same machine and memory is tight. A connection that has been used for dashboards takes about 8 MB there.

Visitors with [public links](sharing.md) can use at most half of the connections.

## The schema

Plotgres keeps its tables in a schema of its own, called `plotgres`. Set `PLOTGRES_DATABASE_SCHEMA` if you have naming rules to follow, or if two installations share one database. In that case, give each its own schema name.

- Write the name without quotes. Capital letters and spaces count: `Reports` and `reports` are different schemas.
- The name can have up to 63 bytes. Plotgres refuses `public`, `information_schema`, names that start with `pg_`, an empty value, spaces at the start or the end, control characters and `$$`.
- Don't use a schema that contains tables of another program. Plotgres refuses connections whose role can read anything in its schema.

**Before you use another name, update every Plotgres installation that connects to this database to a version after 0.2.0**, including those on other servers. Older versions protect the tables of Plotgres only in a schema called `plotgres`. With any other name, they accept a role that can read the schema, and show its tables. Anyone who writes SQL there could then read password and session hashes, the email addresses of users, saved questions and the query history. Connection passwords and stored results are encrypted. Version 0.2.0 and older also ignore the setting, so rename the schema back to `plotgres` before you downgrade to one of them.

Plotgres creates the schema if its role is allowed to. Otherwise, create it as an administrator, here for the role `plotgres`. Plotgres needs no other privileges in the database to run:

```sql
CREATE SCHEMA reports;
GRANT USAGE, CREATE ON SCHEMA reports TO plotgres;
```

If this role should also [restore backups](installation.md#restore-a-backup), make it the owner instead, with `CREATE SCHEMA reports AUTHORIZATION plotgres`. For the restore itself, it also needs permission to create schemas.

### Rename the schema

If you only change the setting, Plotgres creates a new schema and starts empty. Your data is still in the old one, and you get it back by restoring the old name. Until the first user exists, Plotgres logs a warning at each start that the database has the data of another Plotgres.

To keep your data under the new name, [make a backup](installation.md#back-up) and stop every instance of Plotgres. Then rename the schema, either as a superuser or as its owner with the right to create schemas in the database. A name with capital letters, spaces or other special characters needs double quotes here:

```sql
ALTER SCHEMA plotgres RENAME TO reports;
```

Change the setting, and start Plotgres again.

If PostgreSQL says that the new schema already exists, Plotgres probably created it when it started with the new setting. Check that it isn't the one with your data and that nobody has used it. Then delete it with `DROP SCHEMA reports CASCADE`, **which deletes everything in it**, and rename again.

## The encryption key

The key protects the passwords of the databases that you connect. [Security](security.md#the-encryption-key) explains how to keep it safe. To read it from a file, such as a Docker secret, use [`PLOTGRES_ENCRYPTION_KEY_FILE`](#add-or-change-a-setting).

## The public address

`PLOTGRES_PUBLIC_URL` is the address where people open Plotgres. It is optional if they use HTTPS, except in these cases:

- You use plain HTTP, for example `http://localhost:8080` for a test. Browsers don't send a protected cookie over plain HTTP, so signing in fails with an explanation until you set the address. When you [add a proxy](reverse-proxy.md) later, change it to the `https://` address, because with `http://` the session cookie isn't protected.
- A reverse proxy changes the `Host` header. Plotgres can then mistake requests from older browsers for cross-site requests and refuse them, so people can't sign in or save anything. Current browsers send another header that prevents this.
- Plotgres runs below a path, such as `https://example.com/analytics`.
- People sign in through a [provider](sign-in.md), which sends them back to this address.
- Plotgres sends email, or messages to Slack, Microsoft Teams or a webhook. Their links start with this address. Plotgres never takes it from a request, because the sender of a request can put any address in it.

With an `https://` address, Plotgres sends the header `Strict-Transport-Security`. Browsers that have opened Plotgres then use only HTTPS for this host name for one year, on every port, so don't run anything over plain HTTP under the same name. Other host names, including subdomains, are not affected.

The address can have a path, such as `https://example.com/analytics` or `https://example.com/team/analytics`. Every link, cookie and callback address then includes it. Plotgres answers 404 to anything else on the host, except `/healthz` and `/readyz`, which also work at the root, and [two addresses](reverse-proxy.md#below-a-path) for applications that connect by signing in.

**Any other application on the same host can act as the people who are signed in to Plotgres.** Read [what sharing a host means](security.md#other-applications-on-the-same-host) before you do this.

- The proxy must pass on the whole path, because Plotgres removes it itself. There are [examples for proxies](reverse-proxy.md#below-a-path).
- A path can have letters, digits, `-`, `_`, `.` and `~`, in several parts with single slashes between them, and at most 200 characters. No part can consist only of dots. A slash at the end makes no difference. `/healthz`, `/readyz`, `/.well-known` and anything below `/.well-known/` are refused.

If you change the address later, everyone has to sign in again and loses unsaved work and the settings that are stored in their browser. You also have to update public links, embeds, your programs and the addresses that you registered at [providers](sign-in.md).

## Allowed hosts

By default, administrators can connect any database that Plotgres can reach. `PLOTGRES_ALLOWED_HOSTS` limits this to a list of exact host names, addresses, and networks such as `10.0.0.0/8`. A listed name is trusted whatever address it resolves to.

The list applies to the databases that administrators connect, the address of an [import](import.md), and the [webhooks](#webhooks) and [AI model](#ai-sql-assistant) that they enter in Plotgres. It doesn't apply to the servers in `PLOTGRES_DATABASE_URL` and `PLOTGRES_SMTP_HOST`, to [sign-in providers](sign-in.md), or to [Slack](#slack) and [Microsoft Teams](#microsoft-teams), whose hosts are fixed.

Some addresses are treated differently:

- `0.0.0.0`, link-local and multicast addresses, and those where cloud providers keep credentials are always refused.
- Other addresses that start with `0.` have to be listed. OrbStack uses one for `host.docker.internal`, which leads to your own computer (see [a database on the same machine](#a-database-on-the-same-machine)). A network covers them only if it is within `0.0.0.0/8`, so `0.0.0.0/0` isn't enough.

With an [SSH tunnel](security.md#ssh-tunnels), list both the SSH server and the database. Plotgres can't see which address the database has behind the tunnel, so list the host exactly as you enter it in the connection, whether that is a name or an address. A name that can be read as an address, such as `2852039166`, is refused there.

If an address is refused, administrators see a message with the reason and what to do.

## Email

With an SMTP server, Plotgres emails new users a link to choose a password, lets people reset a forgotten one, and can send [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) to email addresses. You can use the SMTP server of any email provider. Without one, administrators pass on the password links themselves, and alerts and reports can only go to [Slack](#slack), [Microsoft Teams](#microsoft-teams) and [webhooks](#webhooks). While [passwords are turned off](sign-in.md#turn-off-passwords), new users get an email that says how to sign in, and no password links are sent.

You usually need four settings, plus the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_SMTP_HOST: "smtp.example.com"
      PLOTGRES_SMTP_USERNAME: "plotgres"
      PLOTGRES_SMTP_PASSWORD: ${PLOTGRES_SMTP_PASSWORD:?}
      PLOTGRES_SMTP_FROM: "Plotgres <plotgres@example.com>"
```

Then open **Settings** in Plotgres and send yourself a test. If it fails, the page shows what the server answered. It also shows the settings, without the password, but you can only change them with environment variables.

**Encryption.** `starttls` is for servers that begin unencrypted and then switch, usually on port 587. If the server doesn't offer STARTTLS, or someone in between strips it from the answer, Plotgres sends nothing. `tls` is for servers that expect TLS from the start, usually on port 465. Both check the certificate. Use `disable` only for a server on the same machine or network that needs no password, because anyone in between can read the links.

If your server's certificate comes from a private authority, put the certificate of that authority into a folder, mount the folder in the same way as the file for [a setting that ends in `_FILE`](#add-or-change-a-setting), and set `SSL_CERT_DIR` to its path in the container. The public authorities stay trusted.

**Retries.** If a message can't be sent, Plotgres tries again after 1, 5 and 15 minutes, then after 1 hour and every 3 hours, until shortly before a day has passed. It tries for one hour to send a link for a forgotten password, at least every 15 minutes, and at once if the person asks again. If the server rejects the message or the recipient, Plotgres doesn't try again. **Settings** lists the messages of the last 30 days, with the reason for each failure.

**Limits.** Each instance sends at most one message a second. A person gets at most 3 links for a forgotten password per hour, and all of them work. Messages that couldn't be sent don't count, but after 10 failed attempts within an hour, asking again has no effect until the hour is over. A message that is still waiting is retried as usual. One IP address can ask 10 times, then has to wait between requests.

To send email only to your organization, set `PLOTGRES_SMTP_ALLOWED_DOMAINS`. Administrators can still pass on a link to anyone else.

## Slack

Plotgres can send [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) to channels of a Slack workspace. Use an incoming webhook for a single channel, or a bot token for several:

| | Incoming webhook | Bot token |
|---|---|---|
| Channels | One, chosen in Slack | A default one, and others that you list |
| In the app at [api.slack.com/apps](https://api.slack.com/apps) | **Incoming Webhooks**, then **Add New Webhook** | **OAuth & Permissions**, scope `chat:write`, then install it. The token starts with `xoxb-` |
| Before the first message | Nothing | Invite the app to each channel, or add the scope `chat:write.public` for public ones |

Set it up with environment variables, along with the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_SLACK_BOT_TOKEN: ${PLOTGRES_SLACK_BOT_TOKEN:?}
      PLOTGRES_SLACK_DEFAULT_CHANNEL: "#alerts"
      PLOTGRES_SLACK_CHANNELS: "#sales, C0123456789"
```

Or set only the public address, and let an administrator connect Slack under **Settings**. The token or webhook address is then stored in the database of Plotgres, encrypted with [the encryption key](security.md#the-encryption-key). If the environment variables are set, they take precedence: the page shows them without the secret, and Slack can't be changed there.

Then send a test under **Settings**. If it fails, the page shows what Slack answered.

- Use the ID for private channels, and add the app to them. You find the ID at the end of the channel's details in Slack. Public channels also work by name.
- Turn off token rotation in the Slack app. Plotgres can't renew tokens that expire, which start with `xoxe`.
- Messages go only to the channels you listed. If you remove one, messages that are still waiting for it aren't sent.
- Values from your databases are sent as plain text, so they can't mention people or channels, or become links.
- Plotgres connects only to `slack.com` and `hooks.slack.com` on port 443. You don't need to add them to `PLOTGRES_ALLOWED_HOSTS`. Outgoing proxies and GovSlack aren't supported.

If Slack asks for a pause, all messages to Slack wait at least that long. After other temporary errors, Plotgres retries as it does for [email](#email). It doesn't retry if the token was revoked, or the channel was archived or removed. **Settings** then lists the message with the reason, and its owner gets an email if email is set up, at most once a day for each channel. A message can arrive twice if Slack accepted it but the answer got lost.

## Microsoft Teams

Plotgres can send [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) to channels and chats in Teams, through a workflow that receives the message and posts it. The older connectors, with addresses at `webhook.office.com`, no longer work: Microsoft [turned them off in May 2026](https://devblogs.microsoft.com/microsoft365dev/retirement-of-office-365-connectors-within-microsoft-teams/).

Do this in Teams, once for each channel:

1. Open **More options (…)** beside the channel, and choose **Workflows**.
2. Choose the template **Send webhook alerts to a channel**. The templates for specific people or for people in your organization need a sign-in that Plotgres can't do.
3. Choose the team and the channel, save, and copy the address. It looks like `https://….environment.api.powerplatform.com/powerautomate/…&sig=…`.
4. Add a second owner to the workflow. It belongs to the person who created it, and can stop when that person leaves.

Your organization has to allow the app **Workflows** in the Teams admin center. According to [Microsoft](https://support.microsoft.com/en-us/office/create-incoming-webhooks-with-workflows-for-microsoft-teams-8ae491c7-0394-4861-ba59-055e33f75498), these templates need no premium licence.

Then add the address under **Settings**, with a name that people will choose from. Or set it with environment variables, which take precedence as they do for Slack. Both ways need the [public address](#the-public-address):

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_TEAMS_WEBHOOKS: ${PLOTGRES_TEAMS_WEBHOOKS:?}
```

- Treat the address as a secret, because anyone who has it can post in the channel. If you add it under **Settings**, it is stored encrypted with [the encryption key](security.md#the-encryption-key) and never shown again.
- "Sent" means that the workflow accepted the message. It answers before it posts, so Plotgres can't tell whether posting worked. Check the history of the workflow in Power Automate.
- Values from your databases are sent as plain text, so they can't mention people or become links.
- Teams accepts at most 28 KB per message. If some cards of a report don't fit, the message says how many. Tables have at most 10 rows and 4 columns.
- Plotgres connects only to hosts below `api.powerplatform.com` on port 443. You don't need to add them to `PLOTGRES_ALLOWED_HOSTS`. The clouds for governments and China use other hosts and aren't supported.

Failed messages are retried [as for webhooks](webhooks.md#answers-and-attempts). When Plotgres gives up, the owner of the alert or report gets an email if email is set up, at most once a day for each name.

## Webhooks

Send alerts and reports as JSON to any other program. [Webhooks](webhooks.md) describes the requests, and how your program checks that they come from Plotgres.

Set the [public address](#the-public-address), then add the webhook under **Settings**. Plotgres creates a signing secret and shows it once. You can also set both with environment variables. Use the same names in both lists, and create each secret with `echo whsec_$(openssl rand -base64 32)`:

```yaml
      PLOTGRES_PUBLIC_URL: "https://plotgres.example.com"
      PLOTGRES_WEBHOOKS: ${PLOTGRES_WEBHOOKS:?}
      PLOTGRES_WEBHOOK_SECRETS: ${PLOTGRES_WEBHOOK_SECRETS:?}
```

- HTTPS is required, with a certificate that is valid for the host. If you have your own certificate authority, mount its certificate and set `SSL_CERT_DIR` to its folder.
- The address is checked against the [allowed hosts](#allowed-hosts) each time a message is sent, using whatever its name resolves to then. Without a list, private networks are allowed too. Hosts in `PLOTGRES_WEBHOOKS` count as listed. Plotgres doesn't follow redirects, and outgoing proxies aren't supported.
- Addresses are treated as secrets, because many contain a key. They don't appear in the settings, the list of messages, the log or errors.
- In the variable, write a comma inside an address as `%2C`.
- To replace a signing secret, choose **Change** beside the name. The old one stops working at once.
- Everyone who can create an alert or a report can choose from the names.

<a id="help-with-sql"></a>

## AI SQL assistant

*A language model of your choice helps people write SQL.*

The [AI SQL assistant](daily-use.md#ai-sql-assistant) proposes SQL from a description, and explains or corrects existing SQL. It is off, and sends nothing, until you do two things:

1. Set up a model, with environment variables or as an administrator under **Settings**.
2. Allow it for each connection, as an administrator, under **More rules** in the settings of the connection. The model then gets what people type, the SQL in their editor, and the names, types, keys and comments of the tables. It never gets rows or results. See [what is sent](security.md#what-the-ai-sql-assistant-sends).

For a model from Anthropic:

```yaml
      PLOTGRES_SQL_HELP_PROVIDER: anthropic
      PLOTGRES_SQL_HELP_MODEL: claude-opus-5-6
      PLOTGRES_SQL_HELP_KEY: ${PLOTGRES_SQL_HELP_KEY:?}
```

For a model on your own server, so that nothing leaves your network. Ollama, vLLM and llama.cpp have this interface, and so do most hosted services:

```yaml
      PLOTGRES_SQL_HELP_PROVIDER: chat_completions
      PLOTGRES_SQL_HELP_URL: http://models.internal:11434/v1
      PLOTGRES_SQL_HELP_MODEL: qwen3-coder:30b
```

Then press **Test connection** under **Settings**. It asks the model for one word and sends nothing from your databases. The test waits for up to 50 seconds, so try again if the model has to be loaded first.

If the environment variables are set, they take precedence: the page shows them without the key, and the model can't be changed there. A key that an administrator enters is stored encrypted with [the encryption key](security.md#the-encryption-key), and has to be entered again if the address changes.

An address without HTTPS works only in the environment variables, where its host also counts as an [allowed host](#allowed-hosts). Use it only in a network that you trust, because the key and the schema are sent unencrypted. An address that an administrator enters needs HTTPS with a valid certificate, and has to be in the allowed hosts if you set them. Plotgres doesn't follow redirects, and outgoing proxies aren't supported.

- **Request size:** choose `PLOTGRES_SQL_HELP_MAX_KILOBYTES` so that a request fits the context window of the model. The default of 40 kB is about 10,000 to 15,000 tokens. Some programs for self-hosted models use a smaller window by default and drop the rest without an error. In Ollama, raise `num_ctx`.
- **Cost:** you pay the provider directly. The limits count requests across all instances, including those that failed or were stopped. **Settings** shows the number of requests in the last 30 days, or for as long as [the history](#history-and-audit-log) is kept if that is shorter, and the tokens that the model counted.
- **Slow models:** Plotgres sends a keep-alive every 10 seconds, so a reverse proxy doesn't end the request while the model is working.

## Trusted proxies

Set `PLOTGRES_TRUSTED_PROXIES` only if a reverse proxy is in front of Plotgres. [Behind a reverse proxy](reverse-proxy.md) explains why and has a complete example.

## History and audit log

Plotgres stores every query with the person who ran it. The audit log records what people do, such as signing in, changing users, access or connections, starting an export or deleting something. Administrators see both under **Activity**. Old entries are deleted once an hour, including those that expired while Plotgres was stopped.

**The query history** is kept for 90 days and has at most 500,000 queries, whichever limit is reached first. 500,000 queries of 400 characters take about 400 MB in the database of Plotgres. The SQL of all queries together is limited to `PLOTGRES_HISTORY_MAX_ROWS` times 2,000 bytes, which is 1 GB by default. If long queries need more, the oldest are deleted earlier. Between two clean-ups, the history can grow beyond its limits.

- If several people [shared one query](security.md#who-runs-a-query-that-several-people-ask-for), each has an entry, although the database ran it once. The list of the slowest queries can therefore show it several times.
- Dashboards that refresh by themselves can fill at most a fifth of the history, so they don't push out the queries that people run. One with 20 cards that refreshes every 10 seconds adds 172,800 entries a day, of which the newest 100,000 stay by default. These entries name the question and its version, and have no SQL. Visitors with [public links](sharing.md) and lists of values each have a separate limit of the same size.
- Runs of [schedules](adr/0011-scheduled-jobs.md), checks of [alerts](daily-use.md#alerts) and runs of [reports](daily-use.md#reports) have the same limits as the history, each counted separately. 20 alerts that are checked every 5 minutes add 5,760 runs and 5,760 checks a day.

**The audit log** is kept for a year. Its size has no limit, except that only the newest 100,000 failed sign-ins stay, because strangers can cause those.

To keep entries for as long as possible, set `PLOTGRES_HISTORY_DAYS` or `PLOTGRES_AUDIT_DAYS` to the maximum of 36500, which is 100 years. The other limits still apply. 0 is refused. PostgreSQL reuses the space of deleted entries, but doesn't return it to the disk by itself.

## Stored results

Plotgres stores the last result of each question [with a schedule](daily-use.md#schedules) in its own database, encrypted with [the encryption key](security.md#stored-results), and deletes old ones by itself.

- One result can take 10 MB after compression, which is often 30 to 50 MB of data. The limits of the connection for rows and size apply first. If a result is larger, it isn't stored and the question runs again for each person. The reason is shown with the run of the schedule.
- All results together can take 1,000 MB. If a new one doesn't fit, the oldest are deleted. The limit for one result can't be higher than this one. PostgreSQL can need up to twice as much disk space if results are replaced often.
- A result is deleted after 35 days, for example if its schedule is paused. With fewer than 31 days, the result of a monthly schedule can be gone before the next run.
- One person can have 50 scheduled questions. Administrators can go above that by giving someone the schedules of other people.

To turn off stored results for a connection, edit it and select **Do not store results** in the section **Access**, under **More rules**. This deletes the results that are already stored, and questions on that connection can no longer be scheduled. There is no setting for all connections at once.

## Due work

By default, Plotgres runs schedules, alerts and reports itself, retries messages that couldn't be sent, and deletes old records. You don't have to set anything for that, as long as the process keeps running.

Some hosts, such as serverless platforms, stop the process between requests. Set `PLOTGRES_DUE_WORK` there:

| Value | What it does |
|---|---|
| `background` | Plotgres does the work itself. This is the default, and the right choice for a container |
| `route` | Plotgres does the work only when something calls it, such as cron |
| `off` | Plotgres refuses new schedules, alerts and reports, and says why. It deletes old records and checks the [rights of database users](security.md#check-what-the-role-can-do) when it starts |

With `route`, set `PLOTGRES_CRON_SECRET` too, and call `/api/due-work` regularly. This crontab line does it every 5 minutes:

```text
*/5 * * * * curl --silent --show-error --fail --max-time 60 --header "Authorization: Bearer $(cat /etc/plotgres-cron-secret)" https://plotgres.example.com/api/due-work
```

The response contains only numbers:

```json
{"succeeded":3,"failed":0,"interrupted":0,"messages_sent":2,"still_due":0}
```

The interval of your calls limits how often anything can run. If you call once a day, a schedule set to every 5 minutes also runs once a day. The forms for schedules, alerts and reports mention this, and administrators can see the time of the last call under **Activity**, **Schedules**. After a longer gap, each schedule runs once for the latest time it missed.

A call ends after `PLOTGRES_CRON_SECONDS` at the latest, so set this below the time limits of your host and of the caller. Questions start in the first half of that time. One that is still running after about two thirds is stopped, counted as `interrupted`, and started again by the next call, so a question that needs longer than that never finishes. The rest of the time is for sending messages. Each can take up to a fifth of the total, and at most 45 seconds.

Calls can overlap, and a container can use the same database at the same time. Nothing runs twice. If the host kills the process during a call, the work is picked up again by the next call after two minutes. In rare cases, a message is then sent twice.

Invitations and password reset links don't wait for a call. Other messages that couldn't be sent are retried with the next call, but only for 24 hours, which can be too short if you call once a day.

Send the secret in the `Authorization` header. It isn't accepted in the URL, because servers log URLs. A wrong secret returns 401 and counts as a failed attempt. Without `route`, the endpoint returns 404.

With GitHub Actions, store the secret in the repository's secrets. GitHub may start a scheduled workflow several minutes late:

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

[Maps](daily-use.md#maps) come with the coastlines and borders of the world, and load nothing from other servers. To show streets and place names, set a tile server:

```sh
PLOTGRES_MAP_TILES_URL=https://tiles.example.com/{z}/{x}/{y}.png
PLOTGRES_MAP_ATTRIBUTION=© OpenStreetMap contributors https://www.openstreetmap.org/copyright
```

[Maps of regions](daily-use.md#maps-of-regions) always show only the countries.

- The address needs `{z}`, `{x}` and `{y}`, and can have `{r}` for high-resolution tiles. The host can't have a placeholder. The tiles have to be images of 256 pixels in the usual Web Mercator projection. Vector tiles don't work.
- The attribution credits the makers of the map, as its licence requires. An address in it becomes a link on the words before it.
- Don't use `tile.openstreetmap.org`. It is [not meant for this](https://operations.osmfoundation.org/policies/tiles/), and it refuses pages that don't say where they come from, which includes those of Plotgres.
- The browser of everyone who sees a map loads the tiles directly from this server, including visitors with a public link or on [other sites](embedding.md). The server therefore learns their IP addresses and which places they look at. To avoid that, run your own, for example with [your own OpenStreetMap tiles](https://switch2osm.org/serving-tiles/).
- Don't put a secret key in the address. Everyone who is signed in, and every visitor with a working public link or token, can read all of it. The host is visible to anyone, because it is in the content security policy of every page, even the sign-in page. A key that is restricted to a website doesn't work, because browsers don't tell the server which page asks.

Plotgres adds this one host to the image sources that its pages may use.

## Logs

Plotgres writes its log to standard error, one JSON object per line. The only plain text is the reason why it couldn't start. With Docker, read it with `docker compose logs plotgres`.

Entries about a request have a `request_id`. An error on the screen shows the same ID, so you can find the entry that belongs to it.

The log has no passwords, session tokens or query strings, and no SQL, parameters or results of queries. If a connection fails, the entry can include the host, the database and the name of the database user. The one secret in the log is the [setup token](installation.md#create-the-administrator): until the first user exists, it is printed at each start, at every log level.
