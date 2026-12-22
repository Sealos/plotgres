# Development

## Setup

You need Docker, Make, Node 24 and [pnpm](https://pnpm.io/installation). Go is optional: without it, the Makefile runs the Go version from `go.mod` in a container, with its caches in Docker volumes.

```sh
make dev
```

This starts PostgreSQL, the server and the web app. Open http://localhost:5173. The server log shows the token that creates the first administrator. Changes to the web app appear at once; restart the command after changing Go code. The Vite server forwards `/api`, `/healthz` and `/readyz` to the Go server on port 8080.

## Commands

`make help` lists every command. The main ones:

| Command | What it does |
|---|---|
| `make dev` | Runs everything needed for development |
| `make check` | Runs every lint, type check, test and the web build, in parallel. Run it before pushing |
| `make test-unit` | Go tests that need no database |
| `make test-integration` | All Go tests, including those that use PostgreSQL |
| `make build` | Builds `bin/plotgres` with the web app inside |
| `make smoke-test` | Builds the container image and tests it against a fresh PostgreSQL |
| `make db-down` | Stops the development PostgreSQL and keeps its data |
| `make clean` | Removes build output and every development container, volume and cache |

`make dev` passes every `PLOTGRES_` variable of your shell to the server, except the listen address and the encryption key.

Variables, for example `make dev PLOTGRES_DEV_PORT=9000`:

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_DEV_PORT` | 8080 | Host port of the server |
| `PLOTGRES_DEV_WEB_PORT` | 5173 | Port of the web app |
| `PLOTGRES_DEV_DB_PORT` | 54329 | Host port of PostgreSQL |
| `DOCKER_PREFIX` | `plotgres-dev` | Prefix of containers and volumes. Change it, and the three ports, to run two checkouts side by side |
| `JOBS` | 4 | Parallel jobs of `make check` |

## Layout

| Path | Contents |
|---|---|
| `cmd/plotgres` | The program: reads the configuration, connects the packages, runs the server or the health check |
| `internal/auth` | Setup, sign-in, sessions and users |
| `internal/config` | Environment variables and their validation |
| `internal/access` | The access level of a user on a connection. Every handler that touches one asks it |
| `internal/connections` | Stored connections, their tests and grants |
| `internal/parameters` | `{{name}}` in SQL, and the validation of values |
| `internal/questions`, `internal/dashboards` | Saved questions and dashboards |
| `internal/runs` | Running queries over HTTP, CSV export and the history |
| `internal/store` | Metadata database: connection pool and migrations |
| `internal/server` | HTTP: routes, access policies, middleware, web app files |
| `internal/secret` | Encryption of connection passwords |
| `internal/pgdial` | Connections to data servers: allowed addresses, TLS and error categories |
| `internal/query` | Runs SQL on data servers: pools, limits, streaming, cancellation and the check of the role |
| `internal/testdb` | A database for each integration test |
| `web` | React app, and the Go package that embeds its build |
| `web/src/ui` | Core components: buttons, fields, dialogs, menus, states |
| `web/src/shell` | Navigation, user menu and page header |
| `web/src/results`, `web/src/charts` | Results table and charts, both drawn from a `ResultSet` |
| `web/src/screens` | Whole screens, given data and callbacks as props |
| `web/src/api` | API client, errors and NDJSON streams |

Each product area gets its own package under `internal`, for example `internal/connections`. It may import `server`, `store` and the areas it builds on. They must not import it: `cmd/plotgres/modules.go` connects them.

## Server configuration

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | required | Metadata database, PostgreSQL 14 or later |
| `PLOTGRES_ENCRYPTION_KEY` or `PLOTGRES_ENCRYPTION_KEY_FILE` | required | 32 bytes in base64, or a file that contains them. Create with `openssl rand -base64 32` |
| `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` or `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Comma-separated keys that can still decrypt, after the encryption key was replaced |
| `PLOTGRES_ALLOWED_HOSTS` | every host | Comma-separated exact host names, addresses and networks that connections may go to. Link-local and cloud metadata addresses are refused even if listed |
| `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Address and port to listen on |
| `PLOTGRES_TRUSTED_PROXIES` | none | Comma-separated addresses or networks whose `X-Forwarded-For` header is believed |
| `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres, for example `https://plotgres.example.com`. Required to use plain `http://`, and behind a proxy that changes the `Host` header |
| `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Rows in one CSV export |
| `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Size of the data in one CSV export |
| `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

Hold secrets in `config.Secret`, which prints as `[redacted]`.

## Add a route

A package returns its routes, and `cmd/plotgres` passes them to `server.New` in `Options.Routes`:

```go
server.Route{
	Method:  http.MethodGet,
	Path:    "/api/connections/{id}",
	Access:  server.SignedIn,
	Handler: http.HandlerFunc(h.get),
}
```

- `Access` is required: `Public`, `SignedIn`, `Editor` or `Administrator`. The server refuses to start if a route has none, so the integration tests fail too. Without a session they answer 401, and with a role that is too low 403.
- A role is only the first check. Handlers still check the access level on the connection with `internal/access`, as described in the [domain model](domain-model.md#permissions).
- Add the route to the table in `cmd/plotgres/api_access_integration_test.go`, which tests it for every role and level and fails if one is missing, and to [the API](api.md).
- `server.CurrentUser(r.Context())` is the user who sent the request. It panics on a `Public` route, which has no user.
- Read something that is spread over tables with `store.InSnapshot`. Use `store.InTx` for changes. It works the same whatever isolation level the database defaults to.
- `GET` handlers must not change anything. Every other method is refused with 403 when it comes from another site, and with 415 unless its content type is `application/json`, even without a body.
- Read the body with `server.ReadJSON`, and answer errors with `server.WriteFailure`. Return a `server.APIError` for expected ones. For any other, it logs the cause and hides it from the client. Start other log entries with `server.RequestAttrs`.
- Answer with `server.WriteJSON` and `server.WriteError`, so that all errors look the same: `{"error": {"code", "message", "request_id"}}`.
- During startup, routes under `/api` answer 503 until the migrations finish, so handlers can rely on the schema. Known paths called with another method answer 405.
- Request bodies are limited to 1 MiB, or 16 KiB on `Public` routes, and 30 seconds. The server keeps at most 2,000 connections open. To accept another, it closes the one that has been idle longest. If all have a request in progress, new ones wait. A response can last as long as it needs, but each write must finish within 30 seconds. Flush streams with `http.NewResponseController`.
- A request that was cut off is logged as `request aborted`, without a status.
- Logs contain the route pattern, not the path, because paths can contain secrets such as share tokens. Do not log query strings, bodies or credentials.

## Users and sessions

[ADR 7](adr/0007-authentication.md) has the reasons. What it leaves open is set in `internal/auth`:

- A session ends after 7 days without use, and 30 days after signing in. Changing a role applies to the next request.
- At most 2 passwords are hashed at once, in each instance. Others wait up to 20 seconds, then get 503.
- After 20 failed attempts from one address (one /64 network for IPv6), further ones are refused with 429 for a time that doubles from 1 second to 1 minute. One address can have 100 attempts in progress, or one after too many failures. In total, 1,000 can be in progress; more get 503. Many fresh addresses together can still fill that limit, so nobody can sign in until their attempts end. People who are signed in are not affected. After 5 failures on one account, from anywhere, attempts on it are not refused but wait first, from half a second to 8 seconds. Failures are forgotten after 15 minutes without an attempt. Each instance counts separately, in memory. An attacker with very many addresses can still guess in parallel and keep the hashing busy, because stopping that would also lock people out.
- Behind a reverse proxy, set `PLOTGRES_TRUSTED_PROXIES`. Otherwise everyone shares the proxy's address, and one attacker can block sign-in for all.
- Events such as failed sign-ins are in the server log. They identify users by id, and never contain the email that was tried.

To call the API with curl, sign in and send the cookie back. curl sends no `Origin`, so it is not taken for another site:

```sh
curl -c cookies -H 'Content-Type: application/json' -d '{"email": "...", "password": "..."}' localhost:8080/api/session
curl -b cookies localhost:8080/api/account
```

## Add a migration

Add the next numbered file to `internal/store/migrations`, for example `0003_create_connections.sql`.

- Each file runs in its own transaction, so it must not contain `BEGIN`, `COMMIT` or statements that cannot run in a transaction, such as `CREATE INDEX CONCURRENTLY`.
- A migration has no time limit, except that it fails after waiting 60 seconds for a table lock.
- Name the schema explicitly: `plotgres.users`.
- Never edit or renumber a migration that has been released. Its checksum is recorded, and the server refuses to start if it changed. Add a new one instead.
- There are no down migrations. While developing, `make clean` gives you an empty database.

## Tests

Files that need PostgreSQL start with `//go:build integration`. Call `testdb.New(t)` to get the URL of an empty database that is dropped when the test ends. Such tests can use `t.Parallel()`. Tests of the API as a whole are in `cmd/plotgres/api_*_integration_test.go`: `newAPI(t)` starts everything behind a real HTTP server, with one database for the metadata and one to query.

## Web app

- Colours, spacing and type come from the variables in `web/src/styles/tokens.css`. Each colour has a light and a dark value. The browser follows the system setting unless the user chose a theme. `tokens.test.ts` checks contrast and that chart colours can be told apart with colour vision deficiency.
- `make dev` serves a gallery of all components with test data at `/gallery`. Production builds do not contain it. To check the compiled and compressed result under the real content security policy, run `pnpm build:gallery` in `web`, then build the binary with `go build -tags webapp ./cmd/plotgres` without another `make build`.
- `AppShell` has two layouts: `page` for lists and forms, `workspace` for screens made of panes, which get the full height and width. Lists of things to open use `ListTable`, one line each.
- Charts and the results table are large, so import `charts/Chart` freely, but load `results/ResultsTable` with `lazy`.
- Values from a database are untrusted text. Never build HTML from them, and do not convert numbers: use PostgreSQL's text except to place a mark in a chart.
- One API client, created with `createApiClient`, reacts to an ended session. Requests outside it would miss that.
- The content security policy forbids inline scripts and every other origin. Inline styles are allowed because the chart and editor libraries need them.
- Production files are compressed during the build. The binary contains the web app only when compiled with `-tags webapp`, so Go tests do not need a web build.
- pnpm refuses package versions younger than three days.

## Screenshots in pull requests

A pull request that changes what people see shows it in its Artifacts tab. Put the images or short videos in a folder outside the repository, then run:

```sh
gh extension install github/gh-pr-artifact # Once.
scripts/publish-screenshots.sh <pull request> <folder>
```

- Name pairs `sign-in-before.png` and `sign-in-after.png`, or `sign-in-light.png` and `sign-in-dark.png`, to show them side by side.
- Running it again replaces the artifact, so publish again after changing the interface.
- The repository is public. Use only made-up data, and check every image for real names, addresses and hosts first.

## Container images

CI publishes images for amd64 and arm64 to `ghcr.io/sealos/plotgres`, after every other check has passed.

| Tag | Contents |
|---|---|
| `latest`, `1.2.3`, `1.2` | Releases, see below. |
| `edge` | The newest commit on `master`. It may be broken or change its database schema in ways that need a fresh database. |
| `sha-<commit>` | One commit on `master`. Commits that follow each other quickly may be skipped. |

Each image comes with a list of its contents and a record of how it was built.

## Releases

Pull requests are squashed, and their title becomes the commit on `master`. It starts with a type, which CI checks:

| Title | Effect on the next version |
|---|---|
| `fix: keep filters after a refresh` | Patch |
| `feat: add pivot tables` | Minor |
| `feat!: require PostgreSQL 15` | Major, or minor before version 1.0. Explain what to do in the pull request. |
| `docs:`, `refactor:`, `test:`, `build:`, `ci:`, `chore:`, `perf:` | `perf` is a patch, the others have none |

Write titles for the people who read the changelog. After each merge, release-please updates a pull request that contains the next version and its changelog. Merging that pull request creates the git tag and the GitHub release, and CI publishes the images. Its checks wait until a maintainer approves them on GitHub, because a workflow created it.

Published versions never change. GitHub locks the tag and the files of a release, though not its notes, and CI refuses to replace an image that has a version number. To correct a release, publish the next one. Only `latest`, `edge` and tags such as `1.2` move, always forward. To pin an image for good, use its digest.

If a version has no images, start CI for its tag: `gh workflow run ci.yml --ref v1.2.3`.

The repository needs these settings: releases are immutable, GitHub Actions may create pull requests, and squash commits take the title of the pull request. Without the second there is no release pull request; without the third, a pull request with a single commit takes the title of that commit and can be missing from the changelog.
