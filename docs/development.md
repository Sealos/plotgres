# Development

<!--
title: Plotgres development guide
description: How to build, test and change Plotgres: commands, code layout, rules for routes, migrations and the web app, what CI checks, and how to release.
-->

Set up a development environment, find your way around the code, and test and release your changes.

## Setup

You need Docker, Make, Node 24 and [pnpm](https://pnpm.io/installation). Go is optional: without it, the Makefile runs the Go version from `go.mod` in a container and keeps its caches in Docker volumes.

```sh
make dev
```

This starts PostgreSQL, the server and the web app. Open http://localhost:5173. The server log shows the token for creating the first administrator. Changes to the web app appear immediately, but after changing Go code you have to restart the command. Vite forwards `/api`, `/healthz` and `/readyz` to the Go server on port 8080.

## Commands

`make help` lists every command. These are the main ones:

| Command | What it does |
|---|---|
| `make dev` | Runs everything you need for development |
| `make format` | [Formats](#formatting) Go, TypeScript, JavaScript, CSS, JSON and YAML in a few seconds |
| `make check` | Runs the linters, type checks, Go tests, tests of the web app and the npm packages, and the web build, in parallel. Run it before pushing |
| `make test-unit` | Runs the Go tests that need no database |
| `make test-integration` | Runs all Go tests, including those that use PostgreSQL |
| `make build` | Builds `bin/plotgres` with the web app inside |
| `make e2e-up` | Runs Plotgres with sample data and accounts. See [end-to-end tests](#end-to-end-tests) |
| `make e2e` | Runs the browser tests in a new environment |
| `make smoke-test` | Builds the container image and tests it against a fresh PostgreSQL |
| `make test-update` | Builds the container image and [updates](#the-update-from-the-last-release) an installation of the last release to it |
| `make import-examples` | Tests the [import](#import-from-other-products) with a real Metabase and Redash |
| `make quick-start` | Follows the [installation](installation.md) and [getting started](getting-started.md) guides with the released image. See [below](#test-the-guides-on-a-clean-machine) |
| `make measure BEFORE=image AFTER=image` | [Compares two versions](#compare-performance) with a large library and many people |
| `make benchmark` | Measures the resources that Plotgres needs, compared with its last release or with other products. See [benchmarks](benchmarks.md) |
| `make programs VERSION=v1.2.3` | Builds the [archives of a release](#programs-without-docker) into `bin/programs` |
| `make site` | Builds the public website. See [Website](#website) |
| `make site-check` | Builds the website and checks its links, anchors, examples and settings, and that it loads nothing from other hosts. Needs Docker Compose for the examples |
| `make site-images` | Takes the [website screenshots](#website-screenshots) from a container |
| `make packages VERSION=v1.2.3` | Builds the [npm packages](#npm-packages) into `bin/packages`. `make test-packages` tests them, `make test-packages-systems` installs them on several systems, and `make check-node` lints and tests their source |
| `make test-go-package` | Tests the [Go package](#go-package) and fetches it like a release. Run `make build-web` before, and commit your changes |
| `make demo` | Builds [the demo](#the-demo), which `make site` then includes |
| `make scan-go`, `make scan-packages`, `make scan-image` | Look for [known vulnerabilities](#known-vulnerabilities) |
| `make lint-chart` | Checks the Helm chart without a cluster. Needs Helm |
| `make test-chart` | Installs the chart with a new image into a new kind cluster, then deletes the cluster. Needs Helm, kubectl and kind |
| `make test-terraform` | Checks the Terraform module and its examples without a cluster. Needs Terraform, or OpenTofu with `TERRAFORM=tofu` |
| `make oidc-up`, `make saml-up` | Start an identity provider for `make test-integration`, or to [try one yourself](#sign-in-providers) |
| `make db-down` | Stops the development PostgreSQL and keeps its data |
| `make clean` | Removes build output and all development containers, volumes and caches |

`make dev` passes every `PLOTGRES_` variable of your shell to the server, except the listen address and the encryption key.

You can set these variables on the command line, for example `make dev PLOTGRES_DEV_PORT=9000`:

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_DEV_PORT` | 8080 | Host port of the server |
| `PLOTGRES_DEV_WEB_PORT` | 5173 | Port of the web app |
| `PLOTGRES_DEV_DB_PORT` | 54329 | Host port of PostgreSQL |
| `PLOTGRES_DEV_POOLER_PORT` | 54331 | Host port of PgBouncer, which the integration tests use |
| `PLOTGRES_DEV_OIDC_PORT` | 5556 | Host port of the OpenID Connect provider |
| `PLOTGRES_DEV_SAML_PORT` | 5557 | Host port of the SAML provider |
| `DOCKER_PREFIX` | `plotgres-dev` | Prefix of containers and volumes: lower-case letters, digits, hyphens and underscores, but not `_e2e` at the end. To run two checkouts side by side, change it and all the ports |
| `JOBS` | 4 | Parallel jobs of `make check` |

### Formatting

`make format` formats Go with gofmt, and TypeScript, JavaScript, CSS, JSON and YAML in `web`, `node`, `e2e`, `website` and `scripts` with oxfmt. You can run it before you commit, but you don't have to: CI fails because of the format of Go, but not of the other files, and the workflow **Format** formats `master` on weekdays and merges the result by itself. `.oxfmtrc.json` names what stays as it is, such as test data and generated files, and `.editorconfig` has the same rules for your editor. To skip the commit that formatted everything in `git blame`, run `git config blame.ignoreRevsFile .git-blame-ignore-revs`.

## Layout

| Path | Contents |
|---|---|
| `cmd/plotgres` | The program: its commands, signals and the way it runs inside Node.js |
| `internal/app` | Wires the packages together and runs the server. Also has the tests of the whole API |
| `internal/filecommands` | The commands `plotgres export` and `plotgres apply` |
| `internal/auth` | Setup, sign-in, sessions and users |
| `internal/signin` | What sign-in providers of every protocol share: sign-ins in progress, requests to the provider and the rule for email addresses |
| `internal/oauth` | Applications that connect to the MCP server by letting people sign in: who they are and what they may request |
| `internal/openid` | Sign-in with Google, Microsoft and other OpenID Connect providers |
| `internal/saml` | Sign-in with SAML 2.0 |
| `internal/delivery` | Messages to people: the table, retries and the list. Independent of email |
| `internal/email` | Sends messages over SMTP, shows the settings and tests them |
| `internal/slack` | Sends messages to Slack channels, and stores, shows and tests the settings |
| `internal/webhooks` | Sends messages to Microsoft Teams and webhooks, and stores, shows and tests their addresses |
| `internal/sqlhelp`, `web/src/sqlhelp` | The AI SQL assistant: settings, what is sent, limits, and the dialog |
| `internal/outbound` | The HTTP client of every channel, with the policy for addresses. Its errors never contain addresses |
| `internal/config` | Environment variables and their validation |
| `internal/address` | The public address of Plotgres: its origin, path and cookies |
| `internal/access` | The access level of a user on a connection. Every handler that touches a connection checks it here |
| `internal/groups` | Groups created in Plotgres: their members and what they grant |
| `internal/connections` | Stored connections, their tests and grants |
| `internal/parameters` | `{{name}}` in SQL, and the validation of values |
| `internal/choices` | The lists of values that people choose parameters and filters from |
| `internal/calendar` | The current day for a connection, which decides what "last 7 days" means |
| `internal/readable` | Formats the dates of periods for messages |
| `internal/richtext`, `web/src/richtext` | The subset of Markdown for texts on dashboards. Both follow the same rules, and their tests read the same `cases.json` |
| `internal/timeline` | Whether a result is a time series, and which row is the latest. `web/src/results/timeline.ts` has the same rules |
| `internal/library` | Folders and tags of questions and dashboards, and bulk actions |
| `internal/browse` | The pages of the library, with questions and dashboards together |
| `internal/events` | Event markers for charts over time: written events, questions that supply events, and which ones visitors see |
| `internal/questions`, `internal/dashboards` | Saved questions and dashboards |
| `internal/lists`, `web/src/pasted` | Lookup tables that people paste: parsing the text, storing it, and resolving names. `web/src/lists` is about something else, the lists of values of parameters |
| `internal/versions` | Stores the state of questions and dashboards before each change |
| `internal/runs` | Running queries over HTTP, exports to files and the history |
| `internal/xlsx` | Writes an Excel workbook row by row |
| `internal/audit` | Records and lists audit events |
| `internal/retention` | The job that deletes old records |
| `internal/paging` | Pagination of long lists, newest entries first |
| `internal/jobs` | Scheduled work: when it runs, as whom, retries and history |
| `internal/results` | Schedules of questions, and their stored results |
| `internal/alerts` | Alerts on the results of questions: conditions, checks and messages |
| `internal/reports` | Scheduled reports of dashboards: their content and messages |
| `internal/pictures` | Draws charts as PNG for emails. `internal/reports` decides what they show |
| `internal/recipients` | Who receives alerts and reports |
| `internal/themes` | Custom colour themes, and which theme each person uses |
| `internal/tokens` | Access tokens: who can create them, settings, limits, and whose request it is |
| `internal/publicapi` | The versioned API for programs, and its OpenAPI description |
| `internal/mcp` | The MCP server and its tools |
| `internal/sharing` | Public links and embedded dashboards: settings, links, keys, embeds, and what visitors can request |
| `internal/store` | Metadata database: connection pool and migrations |
| `internal/catalog` | What a connection's role can read: tables, columns, types and keys, with its cache and routes |
| `internal/files` | [Files](files.md) with questions, dashboards, connections and more: reading, writing, exporting and applying them |
| `internal/importing` | Import from Metabase and Redash: a reader for each, and the plan that both share |
| `internal/foreign` | Combining databases: the SQL for `postgres_fdw` and its check |
| `internal/builder` | Turns the definition of a visual question into SQL |
| `internal/server` | HTTP: routes, access policies, middleware, web app files |
| `internal/secret` | Encryption of connection passwords and stored results |
| `internal/pgdial` | Connections to data servers: allowed addresses, SSH tunnels, TLS and error categories |
| `internal/query` | Runs SQL on data servers: pools, limits, streaming, cancellation and the role check |
| `internal/testdb` | A database for each integration test |
| `internal/store/storetest` | The same with all migrations applied, for tests that need metadata |
| `internal/demo`, `web/demo` | The demo in the browser. See [the demo](#the-demo) |
| `node`, `internal/nodepipe`, `internal/nodehost` | Plotgres inside a Node.js application, as a native program or as WebAssembly. See [npm packages](#npm-packages) |
| `go`, `internal/guard` | Plotgres inside a Go application, and what keeps a panic from ending that application. See [Go package](#go-package) |
| `internal/afterwards` | Counts work that continues after a response, for hosts that stop the process |
| `internal/jshost` | Passes requests from JavaScript to the HTTP server, for the demo and the npm packages |
| `internal/sockets` | Opens every outgoing connection, through the operating system or through Node |
| `internal/testrace` | Skips tests that only draw when the race detector runs, because they would take minutes |
| `internal/testsmtp` | An SMTP server for tests, which can also misbehave |
| `internal/testslack` | The same for Slack and, with other hosts, for Microsoft Teams and webhooks. Tests must never reach the real services |
| `internal/testssh` | The same for SSH tunnels |
| `e2e` | End-to-end tests and the sample database |
| `charts/plotgres` | Helm chart |
| `terraform` | Terraform module that installs the chart, with examples and tests |
| `web` | React app, and the Go package that embeds its build |
| `web/src/ui` | Core components: buttons, fields, dialogs, menus, states |
| `web/src/shell` | Navigation, user menu and page header |
| `web/src/results`, `web/src/charts` | Results table and charts, both drawn from a `ResultSet` |
| `web/src/screens` | The screens for sign-in and setup, which get data and callbacks as props |
| `web/src/api` | API client, response types, errors and NDJSON streams |
| `web/src/routes.tsx`, `web/src/SignedInLayout.tsx`, `web/src/app` | The routes of the web app, the layout around its pages, and what pages share |
| `web/src/pages` | The status page, the page for unknown addresses, and their layout |
| `web/src/gallery` | The [gallery of all components](#structure), only for development |
| `web/src/session` | Setup, sign-in, the signed-in user and unsaved work |
| `web/src/connections`, `web/src/questions`, `web/src/dashboards` | The pages of each area, connected to the API |
| `web/src/editor`, `web/src/sql`, `web/src/schema`, `web/src/workspace` | Writing SQL: the editor and its parameter fields, completion and formatting, the schema browser, and the screens around them |
| `web/src/plan` | Shows the execution plan of a query |
| `web/src/print` | Printing and saving charts as images. See [printing and images](#printing-and-images) |
| `web/src/versions` | Comparing and restoring earlier versions of questions and dashboards |
| `web/src/events` | The page and forms for events, and loading them once for all charts of a page |
| `web/src/library` | The page with all folders, and the dialogs for moving and deleting |
| `web/src/sharing` | The dialog for sharing a dashboard, the list of public links, and the embedding settings |
| `web/src/tokens` | Access tokens in the account and in the settings |
| `web/src/shared` | The page for visitors with a public link. `shared.html` starts it without the rest of the app |
| `web/src/secondFactor` | Setting up an authenticator app, its codes and the recovery codes, for sign-in and the account |
| `web/src/theme` | Light and dark mode, and colour themes: their base colours, the colours derived from them, and the theme file |
| `web/src/groups` | The list of both kinds of groups, and their pages |
| `web/src/users`, `web/src/account` | User administration, and the account settings of each person |
| `web/src/builder` | The visual query builder: the definition, its wording, and the panel for editing it |
| `web/src/deeper` | Drill-down in charts: next steps, the rows behind a value, and links to other pages |
| `web/src/files` | The notes that something is managed by files |
| `web/src/importing` | The import page and its report |
| `web/src/schedules` | When a question runs, in words and as a form, and how old its result is |
| `web/src/alerts` | The list of alerts, the alert form and the history |
| `web/src/reports` | The list of reports, the report form with its preview, and the history |
| `web/src/recipients` | The recipient fields of alerts and reports |
| `web/src/settings` | The server configuration, and the messages that the server sent |
| `web/src/activity` | Current and past activity of all users, for administrators |
| `web/src/runs` | Running a query and exporting it from the browser, and which query a result belongs to |
| `website` | Public website. Its documentation is this folder, `docs` |

Each product area gets its own package under `internal`, for example `internal/connections`. It may import `server`, `store` and the areas it builds on, but those must not import it. `newModules` in `internal/app/modules.go` connects them. There, `add` registers everything that belongs to an area right after creating it: its routes, job, background work, and how long its old records are kept.

## Server configuration

[Configuration](configuration.md) describes every variable. When you add one to `internal/config`, add it there too: `make site-check` compares the page with the chart, which has all of them.

Hold secrets in `config.Secret`, which prints as `[redacted]`.

A new setting also needs a value in the Helm chart, or `make test-unit` fails. In `charts/plotgres`, add it to `templates/_env.tpl` (twice: where it is set, and in the list below), `values.yaml`, `values.schema.json` and `ci/full-values.yaml`. Document it in [kubernetes.md](kubernetes.md), and add it to the settings of the [npm packages](#npm-packages).

## Add a route

Each package returns its routes. `modules.go` registers them with the area and passes them to `server.New` in `Options.Routes`:

```go
server.Route{
	Method:  http.MethodGet,
	Path:    "/api/connections/{id}",
	Access:  server.SignedIn,
	Handler: http.HandlerFunc(h.get),
}
```

Then add the route to the table in `internal/app/api_access_integration_test.go`, which tests it for every role and level and fails if a route is missing, and document it in [the API](api.md).

### Access to a route

`Access` is required, and the server refuses to start if a route has none:

- `Public` needs no session.
- `SignedIn`, `Editor` and `Administrator` answer 401 without a session and 403 if the role is too low.
- `PublicLink` is for visitors, and `Secret` is for programs with a secret for this one route. Neither looks at the session, so the handler checks the link or the secret.

If a request [names a different user](api.md#routes) from the one of the session, every route answers 409.

A route with `Scopes` accepts only [access tokens](#the-public-api). A route without `Scopes` accepts none.

The role is only the first check. Handlers still have to check the access level on the connection with `internal/access`, as described in the [domain model](domain-model.md#permissions). `server.CurrentUser(r.Context())` returns the user who sent the request. It panics on a `Public` route, which has no user.

While an administrator [sees Plotgres as another user](adr/0052-see-as-somebody-else.md), a route is refused unless it sets `WhileLooking`. Set it only on routes that people need for viewing the library, a dashboard or a question, and only if the route changes nothing, returns no file and hides private items. `EndsLooking` is only for the routes that end this mode. In this mode:

- `server.User.ID` belongs to nobody, so comparing it with an owner never reveals anything private. Use `server.User.AccessID` where the person's access counts, but never to decide who owns something.
- In the web app, `user.look` is set and the role is viewer.
- `TestWhileLookingOnlyLookingWorks` lists the routes that work. `TestLookingHidesWhatIsPrivate` tries all of them, using what `quietRoutes` says about each.

### Requests and responses

- Read the body with `server.ReadJSON` and answer errors with `server.WriteFailure`. Return a `server.APIError` for expected errors. For any other error, `WriteFailure` logs the cause and hides it from the client. Start other log entries with `server.RequestAttrs`.
- Answer with `server.WriteJSON` and `server.WriteError`, so that all errors have the same format: `{"error": {"code", "message", "request_id"}}`.
- `GET` handlers must not change anything. All other methods are refused with 403 when the request comes from another site, and with 415 unless the content type is `application/json`, even without a body. `FormFromAnySite` lifts both checks for one route. Only the SAML response route uses it, and such a handler must change nothing. With `ErrorPage`, a refusal is an HTML page instead of JSON.
- Responses to `GET` are compressed. Other methods need `OnlyReads` for that. Never set it on a route that changes something, or whose response contains a secret next to user input. `TestCompressedRoutes` checks the list of these routes. Background: [ADR 31](adr/0031-many-questions-and-small-servers.md).
- Request bodies are limited to 1 MiB and 30 seconds. Routes that need no session accept 16 KiB within 10 seconds, and no body at all with `GET`. Their handlers have to check their rate limits before reading the body: use `auth.Service.ReadPublic` instead of `server.ReadJSON`, or a limit of your own. `TestNothingIsReadBeforeTheLimits` tries every route.
- `MaxBody` changes the size limit for a route without a session, and `MaxTokenBody` for a route with `Scopes`. The handler then has to limit how many of these bodies are read at once.
- Never remove or extend the read deadline while the body is incomplete, even after an error, or the server waits for the rest without a limit. `net/http` removes the deadline itself at the end of a body.
- A response can take as long as it needs, but each write must finish within 30 seconds. `server.FinishBy` limits the whole response. Flush streams with `http.NewResponseController`.
- The server keeps at most 2,000 connections open. To accept another one, it closes the connection that has been idle longest. If all of them have a request in progress, new ones wait.
- During startup, routes under `/api` answer 503 until the migrations finish, so handlers can rely on the schema. A known path called with the wrong method answers 405.
- For a long list with the newest entries first, `paging.Newest` returns the condition, order and limit for the statement, and `paging.Cut` the `next_before` of the response.
- A request that was cut off is logged as `request aborted`, without a status.
- Logs contain the route pattern instead of the path, because paths can contain secrets such as share tokens. Do not log query strings, bodies, credentials, SQL or values. `TestSecretsStayOutOfLogsAndEvents` sends a marker through the main flows and looks for it: add new flows there.

### Read and change metadata

- Use `store.InSnapshot` to read something that is spread over several tables, and `store.InTx` for changes. Both work the same with any default isolation level of the database.
- A request body can take up to 30 seconds to arrive after the session was checked. Every handler that changes something therefore calls `access.Recheck` first in its transaction and continues with the context it returns. `Recheck` refuses anyone who has lost the required role in the meantime. For changes by administrators, `Recheck.AsAdministrator` wraps the whole transaction and also refuses tokens and visitors. Changes to users have their own `asAdministrator` and `asOneself`.
- Handlers that change no metadata, such as sending a test message, call `Recheck.Again` once the body has arrived.
- `TestLateRequestsDoNothing` takes the access away during a request, for every route that is not a `GET`. Describe new routes there, or say why one cannot be tested.
- PostgreSQL can use one plan of a prepared statement for all values of its parameters. That plan cannot use a partial index and is slow for rare values. Write constants, such as a status, into the SQL. `TestListsFindWhatIsRareWithAnIndex` checks the lists.
- Statements that run for every card should be planned once per connection. An array parameter prevents that, so wrap it in `store.Array`. `TestCardIsPlannedOnce` finds statements that are planned repeatedly.
- Record what administrators may want to look up later with `audit.Record`, in the transaction of the change. A new action needs a kind in `internal/audit/audit.go` and words in `web/src/activity/audit.ts`. Never pass it a value that could be a secret.
- A table that only grows needs a `retention.Rule` among the `records` of its feature in `internal/app/modules.go`.

### Query data servers

- SQL that a person wrote always goes through `Execute`. The only exception is `catalog.LoadReads`, which lets PostgreSQL parse the SQL and never runs it.
- For statements of Plotgres itself, borrow a session with `query.Manager.Borrow`, which counts towards the limits of the connection. If they read rows for a person, and more than the system catalogs, call `ApplySettings` in their transaction, so that row-level security knows who is asking.
- Reading from a data server for someone, outside the query history, goes through `Recheck.Read`. It checks the access, and stops reading when the access ends. Use the request that it passes to your function for everything, including the decision about what the person may see.
- `internal/runs/shared.go` runs identical queries once. This always applies to queries of one person, and to those of several people if the connection does not tell the database who is asking. Others join only a query that is already running, so nobody waits because of someone else's limits. `flightKey` decides whether two queries are identical: add everything that can change the rows or who may see them. `keysOf` decides who can share: add everything that makes the rows depend on the person.

### Private questions and dashboards

Questions and dashboards can be private, and a built question can read other questions. Always use the existing functions, and never write out the rule about folder, owner and archive again:

| To do this | Use |
|---|---|
| Open one | `questions.Open` and `dashboards.open`. `questions.Open` also adds the questions that the opened one reads, as the user may see them |
| Open a built question that is not saved | `questions.Compiler.Nest` |
| Find the questions that read a question | `library.ReadersOf`. Ask it when something you add to a question affects them |
| Check whether someone may see one | `library.MaySee`, or `library.MaySeeSQL` inside other SQL |
| Store or send something about a question | `library.RequireQuestion` in the same transaction |
| List them | `library.Listed` |
| Check what the whole team and visitors may see | `access.Shared` |

`TestPrivateItemsAreHidden` covers every route that people who are not administrators use. Add new routes there with a request about something hidden, with a list that stays the same, or with the reason why the route reveals nothing. `TestEveryPartAgreesWhoSeesWhat` compares all the places that decide who sees something, for every role, level, folder and state. Add new places there too.

### Send messages

1. Add a kind to `internal/delivery`, and a composer that writes the message when it is sent.
2. Before the transaction, call `Outbox.Accepts` to check whether the `Destination` can be used now. A destination is an email address, a Slack channel or the name of a webhook.
3. Call `Outbox.Add` in the transaction of the change, and `Outbox.Wake` after it.

Never store the text of the message. If it is about more than the user, name the subject in `Request.SubjectID`, which the composer receives. `Request.UserID` is the person who gets an email when a message through another channel fails for good.

Long messages have `Sections`, such as figures and tables, and `Files`. Each channel decides how much of them fits. If content has to be stored until the message is sent, delete it with `Outbox.WhenFinished`.

To add another way of sending, implement `delivery.Channel` and pass it to `delivery.New` in `modules.go`. If it uses HTTP, take the client of `internal/outbound`. `Message.About` is for channels that programs read. [Webhooks](webhooks.md) promises its fields, so you can add fields but never remove or rename one.

<a id="a-rule-in-go-and-in-typescript"></a>

## Rules shared by Go and TypeScript

Some rules exist twice because both the server and the browser need them, such as how to read a period or draw a chart. Most have a JSON file with examples next to the TypeScript, such as `web/src/results/formulaCases.json`, which the tests of both sides read. When you write such a rule a second time, add a file like this and mention the other side in the comments of both.

## Add a setting to a question or a dashboard

A new setting also has to work in the version history. Background: [ADR 39](adr/0039-versions.md).

1. Read it from the database into `questions.Question`, or into the card, filter or `content` of the package `dashboards`. `contentOf` in `versions.go` of each package creates the document of a version. If the setting is a new field of the question itself, add it there.
2. For dashboards, `restoring.input` in `internal/dashboards/versions.go` decides what is restored, and `restoring.card` does so for a card. Filters and tabs are restored as a whole.
3. If the setting refers to something that can be deleted, drop the reference in `readContents` or `forgetDeleted`, as the foreign key does. Never store the name of the referenced item: `nameLinks` or `show` adds it for people who may see the item now. If saving would refuse the reference, leave it out in `input.leaveOut` or `restoring`, and tell the user. If someone could restore a reference to an item that they may not see, handle it like the list of a filter.
4. Use it in `everySetting` in `internal/app/api_versions_integration_test.go`, with a value that is not the default, and twice if it has an order. If a request that omits the setting keeps the existing value, clear it in `emptied`. `TestEveryColumnIsInTheVersions` fails until the setting is in the versions, and `TestEverythingComesBack` until it can be restored. If something does not belong in a version, add it to `notInVersions` with the reason.
5. Add words for it in `web/src/versions/question.ts` or `dashboard.ts`. The types require them.

If something else refers to a card, filter or tab and is deleted or stops along with it, add it to the comparison in `internal/dashboards/effects.go`. People see that before they restore a version.

Any other code that changes the row of a question or dashboard and its `version` must first call `Keeper.Keep` or `dashboards.KeepVersion`, and set `restored_from` to null.

## Add a kind of job

`internal/jobs` runs scheduled work by the rules in [ADR 11](adr/0011-scheduled-jobs.md). See `internal/results/job.go`, `internal/alerts/job.go` and `internal/reports/job.go` for examples. To add a kind:

1. Create a table for what the schedules are about, with `schedule_id uuid PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE`.
2. Implement `jobs.Kind`, and name it as the `job` of its feature in `internal/app/modules.go`.
3. Call `jobs.Create`, `jobs.Change` and `jobs.Delete` in the transaction that changes your table. They validate the schedule, but you have to check who may do it.

What to consider in the implementation:

- `Run` acts as `run.Owner`. In every run, check with `internal/access` what that user may do now, as you would for a request.
- Send queries with `Background: true`, and borrow sessions with a context from `query.InBackground`, so that people take priority.
- A job has no session. `server.WithOwner` makes the owner the current user, and `access.Recheck` then checks their role and access without a session.
- Store results with `run.Save`. It refuses if another instance has taken over the run, or if the owner has changed. Keep its transaction short, because the run cannot be renewed during it. A run can be repeated, so replace what an earlier attempt stored.
- If you record failures, use `run.SaveLast` instead of `run.Save`, so that only the last attempt counts. A repeated run has the same `run.ID`.
- If your kind has its own history, implement `jobs.Recorder`, which is told about failures and missed times.
- If your kind can have a large number of jobs, call `KeepToHalf` to leave half of the workers to other kinds. For long-running jobs, call `KeepToOne`: each instance then runs one at a time, and their owners take turns.
- The subject of a job can be archived. Call `jobs.Suspend` and `jobs.Restore` from `kept` in `modules.go` when that happens. Check with `internal/library` whether the owner may still see it, in each run and again before anything leaves Plotgres.
- Return soon after the context ends, and set a time limit for everything that waits.
- Return a `jobs.Failure` for errors that people should know about, with `Final` if another attempt is pointless. Its message is stored and shown, so it must not quote a PostgreSQL error, which can contain SQL and values. Do not wrap such texts in other errors either, because all errors are logged.
- Test with several instances, as in `internal/jobs/jobs_integration_test.go`. Tests advance time with an `UPDATE` of `due_at` and `next_run_at`.

Some hosts stop the process between requests. There, a [route](configuration.md#due-work) does the due work, as [ADR 65](adr/0065-due-work-by-a-route.md) explains. If a feature has regular work, add it in `internal/app/modules.go` twice: as `background`, a loop, and as `now`, which does the same once. Work that an instance does only for itself, such as reloading a provider's keys, goes into `own`. Count work that continues after a response with `Outbox.Afterwards`, otherwise the host may stop the process before it is done.

## Add a kind of visualization

Each kind, such as `bar` or `pivot`, is described once on the server and once in the web app. Background: [ADR 38](adr/0038-kinds-of-charts.md).

1. Add a row to `chartKinds` in `internal/questions/kinds.go`. Visitor access, reports, card sizes, time series, checks, the public API and the MCP tools all use it.
2. Add a row to `kinds` in `web/src/charts/kinds.ts`. Names, icons, lists, settings and the rules for series come from there.
3. Add the same facts to `web/src/charts/kinds.json` and an example to `drawnCases.json`. A kind with `Picture` also needs examples in `pictureCases.json`. The tests of both sides read these files, and `TestKindsAreThoseOfTheWebApp` names each file that lacks a kind.
4. Add a migration that allows the kind in the constraints of `visualizations`. `kinds_integration_test.go` fails until then.
5. Define which rows of the result each part stands for, as `partAt` and `part` do in `web/src/charts/model.ts`. Pass that to the `PartContext` when someone activates the part, with the mouse or the keyboard. See [drill-down](#drill-down).
6. Write what is unique to this kind: an entry in `prepare` in `web/src/charts/model.ts`, which the compiler asks for, and the drawing code. That goes into `options.ts` for a canvas, or into a component next to `Pivot.tsx`.
7. Add an [example](#the-examples-of-charts). `TestKindsAreThoseOfTheWebApp` asks for one.

If a kind needs a property that no other kind has, add the property to both descriptions, and do not check for the kind's name elsewhere. `go test ./internal/publicapi -update` writes the new OpenAPI description.

### Pictures in emails

The kinds with `Picture` in `kinds.go` are also drawn for [emails](adr/0058-pictures-in-emails.md) by `internal/pictures`. `chart.go` and `kinds.go` in `internal/reports` decide what they show. For a new kind, set `Picture` and add a function that draws it to `picture` in `internal/reports/picture.go`.

If you change which series, order, colours or sums these charts show, change both the Go code and the web app, and add an example to `web/src/charts/pictureCases.json`, which the tests of both read. To look at the results, `PICTURES_DIR=/tmp/pictures go test ./internal/pictures ./internal/reports` saves the pictures and an email.

The server finds countries with `web/src/charts/countryNames.json`. Run `node scripts/country-names.ts` after changing `countries.json` or `countries.ts`.

<a id="going-deeper-with-a-click"></a>

## Drill-down

Background: [ADR 46](adr/0046-going-deeper-with-a-click.md).

- A `ChartPart` in `web/src/charts/part.ts` names rows of the result, never a label. `partValues.ts` turns it into the groups of a definition or the values of filters. If the rows do not identify the groups exactly, it returns a sentence that says so instead of guessing.
- `PartContext` defines what a click does. Without a provider, a chart does nothing, so every new place that shows charts has to decide.
- `internal/builder/behind.go` finds the rows with the same expression that creates the groups. If a column can form groups in a new way, add it there. `checkEveryPart` in `behind_integration_test.go` compares the rows behind every group with a list of all rows, for every type. Add new types to its table.
- `compare.go` splits a change between two periods ([ADR 50](adr/0050-what-changed-between-two-periods.md)). `addsUp` decides which values can be added up. `compareAll` in `compare_integration_test.go` recalculates each result from the rows behind both periods: use it for every new case. In the web app, `deeper/changes.ts` reads the response.
- `internal/builder/box.go` handles questions about distributions. `TestRandomBoxes` compares its SQL with boxes calculated in Go. The columns are the groups, so `behind.go` and `steps.go` need no special case.
- Cohorts have no parts: `prepareCohorts` in `web/src/charts/cohorts.ts` returns none, and the server refuses `behind` and `compare` for them ([ADR 51](adr/0051-cohorts.md)).
- `steps.go` uses only ordinary filters. `needOf` returns false if no filter means exactly the same as the group.
- `internal/dashboards/clicks.go` decides who may choose a target, who is told about it, and what visitors get. New information in a click stays hidden from visitors until `clickForVisitor` includes it. `TestClicksOfVisitors` and `TestClicksInOtherSites` try to get more than allowed.

## Stored results

`internal/results` stores the results of questions with a schedule. Background: [ADR 14](adr/0014-stored-results.md).

- A result belongs to a `Source`: one version of what the question asks, on one version of its connection. Read it with `SourceOf`, in the same snapshot as the question. If you add something that changes what a question returns, make sure that it increases one of the two versions, in `sameQuery` or in `source` of a connection.
- A `Recorder` is a `query.Consumer`, so it can run next to another one. What it stores becomes visible only after `Complete`.
- `Stored.Read` passes a result to a `query.Consumer` as if it had just been queried. The caller must check the access first.
- `Runner` runs a question for a job, with any `query.Consumer`. The checks of [alerts](adr/0016-alerts.md) also use it, without storing a result. [Reports](adr/0021-scheduled-reports.md) use `RunCard`, which does the same for a card with its filters.

<a id="pasted-lists"></a>

## Lookup tables

The code calls them lists. Background: [ADR 49](adr/0049-pasted-lists.md).

- `parameters.Template.WithLists` adds the lists to SQL, and `parameters.ReadLists` does so for SQL that Plotgres generated. Nothing else adds them. Any code that parses SQL in order to run it has to add the lists, or `Bind` refuses the SQL.
- `lists.Find` decides which lists someone may use in unsaved SQL, and `lists.QueueOfQuestions` in saved questions. `questions.Open` adds them.
- No response may reveal whether a private list or question has a certain name. `TestNamesOfListsTellNothing` compares a used name with an unused one. Add each new endpoint that takes the name of a list.
- Code that makes a question available to the team calls `library.CheckReaders`, which also looks for lists that were never shared with the team.
- Call `questions.Service.ListChanged` in every transaction that changes a list.
- `internal/lists/reading_test.go` has a line for each way to write a number or a day. Add one before you change how something is parsed.

<a id="help-with-sql"></a>

## AI SQL assistant

Background: [ADR 54](adr/0054-help-with-sql.md).

- Only `compose` in `internal/sqlhelp/prompt.go` writes what is sent. It receives an `input`, which has no field for data, and a catalog. If the catalog gains new information, `describeTable` omits it until you add it. `TestOnlyNamesTypesKeysAndComments` and `TestOnlyTheSchemaIsSent` compare everything that is sent.
- The preview and the request must keep coming from the same function, `prepare`, because people read the preview and agree to the request.
- An answer is plain text. Never render it as HTML or Markdown, and never run it.
- Tests must never call a real model. The end-to-end tests use `e2e/model/server.ts`, and the integration tests use `testslack` with another host.
- To try it with `make dev`, start the test model with `node e2e/model/server.ts` and pass `PLOTGRES_SQL_HELP_PROVIDER=chat_completions`, `PLOTGRES_SQL_HELP_URL=http://host.docker.internal:8000/v1` and `PLOTGRES_SQL_HELP_MODEL=made-up`. If Go is installed on your computer, use `localhost` as the host.

## Maps

Background: [ADR 30](adr/0030-maps.md).

- `query.Request.ConvertPlaces` wraps the person's statement in another one that converts PostGIS values to GeoJSON, see `internal/query/places.go`. Everything except exports and the public API sets it. A new way to run a query should too, unless it is for a file or a program: see `exact` in `internal/runs`.
- If the wrapper needs another PostGIS function, call it with all arguments and their exact types, and add it to `placeFunctions`. `TestConvertingPlacesRunsNothingOfOthers` then tries it with functions that someone else defined.
- A value that could not be converted stays in the PostGIS format. The web app can tell from its first bytes whether the reference system is missing.
- `prepareMap` in `web/src/charts/mapModel.ts` decides what is drawn, and needs no browser. `MapCanvas.tsx` draws it with Leaflet and is loaded only when needed.
- Never pass Leaflet a string from a result, because it treats strings as HTML. Pass an element with `textContent`.
- `scripts/map-outlines.ts` creates the coastlines and borders from two Natural Earth files. `scripts/map-countries.ts` creates the country shapes from another one, and says where to get it.
- A region map is a map whose places are countries: `prepareRegions` in `web/src/charts/regionModel.ts` creates the same `MapChart`, with the regions below it. `web/src/charts/countries.ts` finds a country by its name or code. Add other common names to `otherNames` there. This code is loaded only for region maps, so `prepareChart` takes it as an argument and returns `loading` without it.

Tests that need PostGIS begin with `testdb.NeedPostGIS(t)`. It skips them if PostgreSQL does not have PostGIS, as with `make db-up`. CI has it and sets `PLOTGRES_TEST_NEEDS_POSTGIS`, which makes them fail instead. To run them locally, start a server from [compose.test.yaml](../compose.test.yaml), for example with `docker compose --file compose.test.yaml up --detach --wait tested-19`, and point `PLOTGRES_TEST_DATABASE_URL` to it on port 25432. The image exists only for amd64, so it is slow on other machines.

<a id="paper-and-pictures"></a>

## Printing and images

Background: [ADR 35](adr/0035-dashboards-as-a-file.md).

- `print/usePrinting.tsx` prints a sheet that is drawn beside the page, so nothing on the screen changes. It takes a function that creates the sheet from the results that the page already has. Never load anything for it.
- `PaperContext` in `charts/paper.ts` tells components that they are on paper or in an image, where nobody can click, hover or scroll. Leave out buttons, write tooltip content as text, and never let anything scroll. Draw immediately in a `useLayoutEffect`, because printing from the browser menu waits for nothing. Anything that is not ready immediately has `waitingMark` until it is.
- What someone changed on the screen, such as a series that is switched off, goes into the `ShownMemory` of the card, where the print code reads it.
- `print/layout.ts` decides which cards stay next to each other. A new kind of chart declares how much space it needs in `measure` of `print/Sheet.tsx`.
- Container units such as `cqi` do not work on paper in Firefox, so use the width from `usePaperWidth`. WebKit calculates `vw` from the window instead of the paper. For these reasons, font sizes never depend on the paper, and text that is too wide wraps.
- Paper does not depend on the device. `print/sizes.module.css` has the token sizes in pixels. If paper uses a rule in `rem`, add one in pixels under `[data-paper]`. Container queries have no effect there.
- `print/toCanvas.ts` draws the elements of a chart on a canvas for an image. It supports backgrounds, borders, text, canvases and map shapes. If a chart uses something else, such as a gradient, add it there.
- `savedPdf` in `e2e/printing.ts` returns the text of each page of the PDF that Chromium creates. `print.spec.ts` has a card of every kind: add new ones. Look at the pages yourself too, because the text can be there but covered.

## Public links

A visitor is `server.WithVisitor`: the person who created the link, with `User.Link` instead of a session. Background: [ADR 18](adr/0018-public-links.md).

- Visitors have the role `viewer`. `internal/access` looks up the role of the person who created the link, because the levels depend on it. If you check access in the usual ways, with `access.Recheck`, `Recheck.Read` or the levels, the checks work for visitors too.
- Work for a visitor uses a context from `store.ForVisitor`, which limits visitors to half of the connections to the metadata database. Requests with a link already have it.
- A result for visitors is complete in memory before it is sent, and the memory of all visitors together is limited, see `runs/answers.go`. `forVisitor` trims the result for each delivery: `questions.Visualization.Drawn` returns the columns that a chart draws, from [the description of its kind](#add-a-kind-of-visualization). Change it together with `prepareChart` in `web/src/charts/model.ts`.
- Everything that a visitor receives is a field of `dashboards.VisitorView` or a line of `runs/visitor.go`. Before you add something, consider that strangers will read it. `TestPublicAnswersContainNothingElse` lists all of it.
- Events are selected one by one for each link, see [ADR 48](adr/0048-events-on-charts.md). Never replace that with a rule that future events could match.
- A link never reveals whether a value is in a list that it does not show. `internal/dashboards/fixed.go` refuses such values before looking anything up, and an embed does not query the list, see [ADR 43](adr/0043-lists-that-a-link-does-not-show.md).
- Visitors see a new error as `card_failed` unless you add it to `toVisitor`.
- If a dashboard, card or connection gets a new rule about who may see it, apply it to visitors too. `api_sharing_integration_test.go` tests each way in which a link ends.
- The list of [public tables](adr/0028-public-tables.md) is derived from the links. If a link can show something new, add it to `linkedOn` and `cardsShown` in `internal/sharing/tables.go`. If a question can read data in a new way, add it to `questions.Source`. `internal/catalog/reads.go` asks PostgreSQL about the rest. Report what it cannot know as a `Doubt`, and never leave the table out silently.
- The build fails if `web/src/shared` imports the router, the session, the shell or the editor, because everything that it imports ends up in the page for visitors.

An embed is a link with `Signed` ([ADR 40](adr/0040-signed-embedding.md)). Code that checks only for `User.Link` applies to both. The differences are in `internal/sharing/embed_*.go` and `internal/dashboards/embed.go`.

A signed value decides whose rows someone sees. All code that passes values to a question goes through `CardQuery.SignedParameters`, and `given.needed` in `internal/runs` names the parameters that must not get lost. If SQL gets another way to omit a part, `parameters.Template.Drops` has to recognize it. Anything cached for visitors uses `User.Principal`, which includes the signed values. `api_embedding_integration_test.go` has a test for each attack: add new ones there.

## Import from other products

Background: [ADR 41](adr/0041-import-from-other-products.md).

- `metabase*.go` and `redash*.go` in `internal/importing` read a product and create a `found`, which is independent of both. `plan.go` compares it with what exists in Plotgres, and `write.go` carries out the plan. Only `source.go` opens a connection.
- When Plotgres gains a feature, such as another chart type, update the function that converts it and remove its note. Content that was imported before is updated by the next import, because its hash changes.
- Use `approximate` to report what is different after the import, and `skip` for what would silently give other numbers.
- A plan must be identical each time it is created, or the import refuses it. Never let the order of a map decide something.
- `testdata` has responses of real installations, with only the fields that Plotgres reads. The tests replay them, also in `internal/app/api_import_integration_test.go` and, in the browser, in `e2e/tests/import.spec.ts`. If a reader requests something new, record them again:

```sh
make import-examples
```

This starts a sample database and then Metabase and Redash, one after the other. It fills them through their APIs, reads them, runs every converted question and writes `testdata`. It needs 3 GB of memory and a few minutes, and does not run in CI.

`IMPORT_PRODUCTS=redash` runs only one of them. `IMPORT_METABASE` and `IMPORT_REDASH` choose the versions, for example `make import-examples IMPORT_METABASE=v0.58-lts IMPORT_REDASH=10.1.0.b50633`. Add a new version to `isTested`, the tests and [the guide](import.md).

## Files

Background: [ADR 55](adr/0055-content-in-files.md).

- `model.go` in `internal/files` has a type for each kind of file, and `yaml.go` writes and reads all of them by their fields. A new setting of a question or dashboard works without changes here if it is in the API types, and `TestEveryFieldSurvives` tries every field. There are two exceptions. If the usual value is not the zero value, add it to `usual`. If the setting refers to something by an identifier, both `export.go` and `apply_library.go` have to translate it.
- Add new settings to `everything` in `internal/app/api_files_integration_test.go`, which exports, applies to an empty installation and exports again.
- A dry run is a real run that is rolled back at the end. Its report must be the same each time, so never let the order of a map decide something, and do not mention an identifier that was just created.
- Errors that a person can correct are a `wrong` or a `server.APIError`, which `applying.try` puts into the report. Every other error ends the run.
- Report something that the person may not know about as `absent`, exactly as if it did not exist.
- `TestTheGuideForFiles` applies the example in the guide.
- If the meaning of a field changes, raise `Format` and convert older files in `parseAll`.

## The public API

Background: [ADR 23](adr/0023-public-api.md).

`internal/publicapi` is a promise to users. You can add endpoints and fields, but never remove or rename one. To add an endpoint, add it to `endpoints` and to the table in `internal/app/api_tokens_integration_test.go`, then update the description with `go test ./internal/publicapi -update`.

### Tokens

- A request with a token has a `server.User` with `Token` instead of a session. If you check access through `internal/access` in the usual ways, it works for tokens too.
- With a service token, `User.ID` is the ID of the token and is not in any table of users. For a column that refers to a person, use `User.PersonID()`, which is nil in that case. `audit.CurrentUser` does so too.
- No token has the administrator role, so a check for that role always refuses tokens. The only exception is `access.RequireAdministratorFor`, for [files](#files).
- Whatever ends all sessions of a person has to end their tokens. `revokeSessions` does both.
- `TokenState` in `internal/access/tokens.go` is the only place that decides whether a token works. Requests, changes and running queries all ask it, so add any new reason to end or pause a token there.
- A route with `InspectsToken` has its own limits, so it still answers a token that has reached the limits for its other requests.
- `TestTokensWorkNowhereElse` sends a token to every other route. The other attacks have tests marked with an `// Attack:` comment or named `TestAttack…`.

### Create and change content

- `internal/publicapi/building.go` has the types and one method for each operation. Both the endpoints and the MCP tools use them, so neither has rules of its own. The rules are in `questions`, `dashboards`, `library`, `results` and `alerts`, in `api.go` where that file exists.
- Tokens must not change anything that sends data out of Plotgres by itself. `library.KeepInside` lists these things: add new ones there, such as a new kind of message. `TestATokenPublishesNothing` tries each of them. `keepForOthers` next to it covers what others lose when something becomes private: add new ways to use a question there.
- Anyone who can save a question with a new query and run it can read everything, so all operations that do this need `sql:run`. Call `server.RequireScope`.
- The tag `input` is for the schema of a tool: `optional` for a field that responses always have but requests can omit, and `-` for one that a program cannot send.
- An MCP tool needs its scopes, what it `does`, and the sentence `asData` in its description. It returns an `answer` made of parts, with `long` or `list` for anything that can be long. For every tool, `answer.encode` marks the content as data and enforces the limit in bytes, and `encodeError` does so for errors.

### Applications that sign in

`internal/oauth` has the rules of the protocol and uses no database. The rest is in `internal/tokens/applications.go`. Background: [ADR 34](adr/0034-sign-in-for-applications.md).

The tokens of these applications work only on routes with `ForApplications`. A route with `Form` accepts a form from a program. To try it with `make dev`, set `PLOTGRES_PUBLIC_URL=http://localhost:5173`. The application can then run on your computer too, with an address such as `http://localhost:9000/client.json`. `e2e/application.ts` is a small example.

### Examples in the documentation

The end-to-end tests run the examples of two pages, so keep them working. `e2e/tests/tokens.spec.ts` runs every example of `docs/public-api.md` with `curl` and `python3`, after replacing the address, the token and the question's identifier. `e2e/tests/sharing.spec.ts` runs the site in `docs/embedding.md` as it is written there.

## Users and sessions

Background: [ADR 7](adr/0007-authentication.md). `internal/auth` sets these limits:

- A session ends after 7 days without use, and 30 days after signing in or changing the password. `access.ValidSession` is the only condition for that: use it wherever a session is read. A changed role applies from the next request, and stops running queries that the person may no longer run.
- An invitation or reset link from an administrator works for 24 hours. A link that someone requested on the sign-in page works for 1 hour.
- One address can request a forgotten password 10 times. After that it has to wait between requests, from 30 seconds up to 10 minutes. One user gets at most 3 of these links per hour, which all work until one is used. If they cannot be delivered, requests cause at most 10 attempts per hour. At most 100 requests wait to be processed, and further ones get 503, whichever user they are for.
- Each instance hashes at most 2 passwords at once. Others wait up to 20 seconds, then get 503.
- After 20 failed attempts from one address (one /64 network for IPv6), further ones are refused with 429 for a time that doubles from 1 second to 1 minute. One address can have 100 attempts in progress, or 1 after too many failures.
- After 5 failures on one account, from any address, attempts on it are delayed by half a second, doubling up to 8 seconds. They are not refused.
- In total, 1,000 attempts can be in progress, and further ones get 503.
- Failures are forgotten after 15 minutes without an attempt. Each instance counts separately, in memory.

Many different addresses together can still reach the total limit. Until those attempts end, nobody can sign in, but people who are already signed in are not affected. An attacker with very many addresses can also guess in parallel and keep the hashing busy.

Behind a reverse proxy, set `PLOTGRES_TRUSTED_PROXIES`. Otherwise everyone shares the proxy's address, and one attacker can block sign-in for all.

The server log has events such as failed sign-ins. They identify users by ID and never contain the email that was tried.

To call the API with curl, sign in and send the cookie back:

```sh
curl -c cookies -H 'Content-Type: application/json' -d '{"email": "...", "password": "..."}' localhost:8080/api/session
curl -b cookies localhost:8080/api/account
```

### Sign-in providers

Background: [ADR 13](adr/0013-sign-in-providers.md).

- `internal/openid` finds out who someone is and passes an `auth.Person` to `internal/auth`, which decides which account they get. A package for another protocol does the same.
- `Email` of a person is empty unless the provider verified it, and `MayConnect` is set only if the operator listed its domain. Keep both rules, because together they connect people to existing accounts.
- Provider names are only for display. Look up a provider by its ID or issuer.
- The integration and end-to-end tests use [Dex](https://dexidp.io), a real provider, in a container configured by `e2e/openid/dex.yaml`. For cases that no real provider produces, such as invalid tokens, and for the claims of Google and Microsoft, `internal/openid` has a server that signs whatever a test wants.

To try OpenID Connect with `make dev`, start Dex and pass the settings. Sign in as `nele@example.org` with `made-up password`:

```sh
make oidc-up
PLOTGRES_OIDC_ISSUER=http://oidc.localhost:5556/dex PLOTGRES_OIDC_CLIENT_ID=plotgres \
  PLOTGRES_OIDC_CLIENT_SECRET=made-up-client-secret PLOTGRES_OIDC_ALLOWED_DOMAINS=example.org \
  PLOTGRES_OIDC_DEFAULT_ROLE=viewer make dev
```

If Go is installed on your computer, use `localhost` instead of `oidc.localhost`.

#### Groups

Background: [ADR 24](adr/0024-groups-of-providers.md).

- `auth.Person.Groups` is nil if groups are not read. If the groups could not be determined, set `Problem`, and never pass only some of them. An empty list means that the person is in no group.
- `internal/auth/groups.go` stores who is in which group, and `roles.go` decides the role. Code that ends a group or an identity calls `settleRoles` in the same transaction, after `lockAdministrators`. `users.role` is always the effective role, so nothing else has to know about groups.
- If the provider did not confirm that the person left, end the memberships with `endUnconfirmed`. It makes sure that losing a group this way never gives anyone a higher role.
- Every new way to sign in has to call `applyGroups` with `signsIn`, because each sign-in ends the memberships that it does not confirm.
- `access.HasGroups` and `access.GroupsUntil` return who gets something from groups, and until when. Sessions and the pausing of tokens use them.
- `internal/access` adds what groups grant to each level. `access.GroupAccess` is the only place that knows who gets something from a group, whether it comes from a provider or was [created in Plotgres](adr/0033-groups-of-people.md). No other code may use `connection_grants` or the tables of the groups to decide something. Tests about access from groups should cover both kinds, see `bothKinds` in `internal/app/api_groups_integration_test.go`.
- Dex sends groups for `greta@example.org`, with the scope `groups`. For Microsoft Graph and invalid claims, use the server in `internal/openid`.

#### SAML

Background: [ADR 20](adr/0020-saml.md).

- `inspect` in `internal/saml/document.go` refuses everything that an ordinary response does not contain, before the library sees it. If a real provider needs more, allow exactly that, and add the document to the tests.
- `internal/saml/attacks_test.go` has one test for each known attack, and needs no database. An update of `crewjam/saml` must pass them. Read its security advisories too.
- `internal/saml/idp_test.go` signs whatever a test wants. The integration and end-to-end tests also use [Mock SAML](https://github.com/ory/mocksaml), a separate implementation in a container. It lets anyone sign in as anyone, and gets a new key at each start.
- To try it with `make dev`, run `make saml-up` and set `PLOTGRES_SAML_METADATA_URL=http://saml.localhost:5557/api/saml/metadata`, `PLOTGRES_SAML_ID_ATTRIBUTE=id`, `PLOTGRES_SAML_ALLOWED_DOMAINS=example.org` and `PLOTGRES_SAML_DEFAULT_ROLE=viewer`.

## Add a migration

Add the next numbered file to `internal/store/migrations`, for example `0003_create_connections.sql`.

- Never edit or renumber a migration that has been released. Its checksum is recorded, and the server refuses to start if it changed. Add a new one instead.
- Each file runs in its own transaction, so it must not contain `BEGIN`, `COMMIT` or statements that cannot run in a transaction, such as `CREATE INDEX CONCURRENTLY`.
- A migration has no time limit, except that it fails after waiting 60 seconds for a table lock.
- Name the schema explicitly: `plotgres.users`. See [the name of the schema](#the-name-of-the-schema).
- There are no down migrations. During development, `make clean` gives you an empty database.

## The name of the schema

People can [choose the name](configuration.md#the-schema) of the Plotgres schema, but in the code it is always `plotgres`. Write `plotgres.` before every table, in queries and migrations. If the configured name is different, `internal/store/schema` replaces it on the way to the server. Background: [ADR 19](adr/0019-name-of-the-schema.md).

- It replaces `plotgres.`, `"plotgres".` and `SCHEMA plotgres`, in exactly this form. The rest of a statement stays unchanged, including strings, comments and values.
- In a string, it replaces `plotgres` only at the start of an argument written directly in `to_regclass('plotgres…')`, `to_regnamespace('plotgres…')` or `hashtextextended('plotgres …')`. Do not write `'plotgres.users'::regclass`.
- Do not write strings with backslashes, such as `E'it\'s'`, because `internal/store/schema` would misjudge where the string ends.
- It works only on connections from `store.Open`. A test that opens its own connection uses `testdb.Connect`. Pass `testdb.Schema()` to both, so that the tests can run with another name, as CI does for the packages that open a store:

  ```sh
  make test-integration PLOTGRES_TEST_DATABASE_SCHEMA='My "BI" data'
  ```

- Data servers are different: there, `schema.Installations` finds every Plotgres by its tables `schema_migrations` and `instance_settings`. If a migration changes the columns that it looks for, versions before and after it must still recognize each other.

Take advisory locks with a text that starts with `plotgres `: `pg_advisory_xact_lock(hashtextextended('plotgres schedules of ' || $1, 0))`. Two installations in one database then do not block each other. A number in the SQL also works, but only as the single argument: `pg_advisory_xact_lock(7203684113)`. A key that is a parameter or consists of two numbers would be the same for both installations. Never change the key of a released lock, because two versions run at the same time during an update.

## The public address

`address.Public` is where people open Plotgres. It can include a path, but most code does not need to know: `internal/server/path.go` removes it from each request, so routes have none. Everything that leaves the server needs it:

- `To("/questions/1")` is for links, and everything else that people or programs open.
- `Origin()` is for what browsers compare: the `Origin` header and the content security policy. It has its own type and never includes a path.
- `Cookie` and `CookieName` create every cookie. Never write one by hand.
- In the web app, `src/address.ts` does the same: `onServer` for requests, `fromElsewhere` for addresses that people copy, and `storageName` for keys in browser storage. Router links need nothing. Never write `fetch("/api/…")` or `window.location.origin`.

The build does not know the path. Scripts and styles find each other with relative addresses, and the server inserts the path into the pages when it starts. Background: [ADR 63](adr/0063-below-a-path.md).

To run the integration tests that have a public address below a path, as CI does together with another schema name:

```sh
make test-integration PLOTGRES_TEST_PATH=/team/analytics
```

## Tests

Files that need PostgreSQL start with `//go:build integration`. Call `testdb.New(t)` to get the URL of an empty database that is dropped when the test ends. These tests can use `t.Parallel()`. Tests of the whole API are in `internal/app/api_*_integration_test.go`: `newAPI(t)` starts everything behind a real HTTP server, with one database for the metadata and one to query.

Databases and servers for tests:

- `storetest.New(t)` returns a metadata database with all migrations applied. They run once per package, and each test gets a copy. The package needs `func TestMain(m *testing.M) { storetest.Main(m) }`. Use `testdb.New(t)` for databases that people query, and for testing the migrations themselves.
- `make pooler-up` starts PgBouncer in transaction mode, and `PLOTGRES_TEST_POOLER` is its host and port. `make test-integration` does both. Tests of behaviour that depends on a transaction or session use `everyWay` in `internal/query`, which runs them directly and through the pooler.
- `testdb.NewForeign(t)` returns a database on another server, for tests of foreign tables. When CI [runs all versions](#postgresql-versions), it pairs the oldest with the newest: 14 with 19, 15 with 18, 16 with 17. In a pull request that tests only 19, both servers are 19. CI sets `PLOTGRES_TEST_FOREIGN_DATABASE_URL`, and `PLOTGRES_TEST_FOREIGN_ADDRESS` for the host and port that the first server has to use. Without these variables, it is the same server, which then connects to itself.

Security tests to extend:

- `internal/query/rights.go` writes SQL that people run in their own databases. `TestTheSQLTakesTheRightAway` runs it and checks the result: add each new right there. Names in that SQL come from the database, so always quote them and never put them in a comment.
- `internal/query/excess.go` decides which rights lead to a [warning](adr/0068-watching-database-users.md). If you add a right to `rights.go`, classify it there and add a case to `TestExcessOfRights`.
- The SQL of `internal/query/identity.go` runs in the databases of others and has to withstand any SQL. Add each new idea for getting around it to `TestSignedIdentityCannotBeChanged`.

Integration tests spend most of their time waiting, so avoid unnecessary waits:

- Wait for a signal, such as a line in the log or a row, with `await`, and never for a fixed time. A fixed time is right only to show that something does *not* happen.
- PostgreSQL sends rows once it has 8 kB of them, so a slow query with short rows seems to hang until then. Add `repeat('x', 9000)`.
- Failed sign-ins to one account take longer each time, up to 8 seconds. Use a new email address for each.
- Each session of a role starts with the settings of that role. Undo a short `statement_timeout` before the test continues with something else.
- Use `t.Parallel()` in every test except those that measure memory.

Tests of the web app wait for what they expect with `findBy…` or `waitFor`, and never for a fixed time. The limits in `vite.config.ts` and `test/setup.ts` exist only to stop tests that hang. An effect can run after its component has appeared. To check that something is fast enough, use `test/growth.ts`, which counts only the CPU time of the test.

## End-to-end tests

New screens and endpoints need end-to-end tests. These run the production image with a real PostgreSQL, in Chrome, with nothing in Plotgres mocked. CI runs them on every pull request that could affect them. `make check` does not include them, so run `make e2e` too before pushing.

| Command | What it does |
|---|---|
| `make e2e-up` | Builds and starts everything from scratch, then prints the address, one account per role and the logins of the sample database. Ctrl-C removes everything |
| `make e2e-up DEV=1` | The same, with the web app from Vite, so that changes to it appear immediately. Restart after changing Go code. Other values of `DEV` have no effect |
| `make e2e` | Starts a new environment, runs the tests in it and removes it. The first test completes the setup in the browser |
| `make e2e-ui` | The same, in the interactive test runner. It also accepts `DEV=1` |
| `make e2e-test` | Runs the tests against a running `make e2e-up`. Give both the same variables |
| `make e2e-down` | Removes the containers of an environment that was killed before it could clean up. A Vite server started with `DEV=1` must be stopped by hand |

`ARGS` is passed to Playwright: `make e2e ARGS='tests/session.spec.ts --headed'`. The tests use the installed Google Chrome, or Playwright's own Chromium when `CI` is set.

To run several environments at the same time, give each its own `DOCKER_PREFIX` and ports: `E2E_PORT` (8090), `E2E_DB_PORT` (25439), `E2E_OIDC_PORT` (5566), `E2E_SAML_PORT` (5567) and, with `DEV=1`, `E2E_WEB_PORT` (5183). `E2E_IMAGE` runs an existing image instead of building one.

`make e2e E2E_PATH=/analytics` runs the same tests with Plotgres [below that path](reverse-proxy.md#below-a-path). Tests write addresses without the path, such as `page.goto("/questions")`, and `e2e/path.ts` adds it. A script that a test runs in the page has to use `url` or `path` of `environment.ts` itself. With `E2E_PATH`, every test fails if a page requests something outside the path. CI runs a few files this way. It does not work with `DEV=1`.

### Results

`e2e/test-results/<DOCKER_PREFIX>` has the results of the last run. For each failed test, `failures` has a trace, a screenshot and the server log from that time. `report` shows the same as a web page. In CI, they are in the artifacts `browser-tests-…` if a test failed, even if it passed when repeated. A test that passes only when repeated is reported as flaky: find the cause.

### Add a test

```ts
import { expect, screenshot, test } from "../fixtures.ts";

test.describe("as a viewer", () => {
  test.use({ role: "viewer" }); // page and request are signed in. Leave it out to be signed out.

  test("the start page shows the status", async ({ page }) => {
    await page.goto("/");
    await expect(page.getByRole("status")).toContainText("Ready");
    await screenshot(page, "status");
  });
});
```

- Tests run in parallel, in any order, on one server. Create what the test changes, with a unique name, and do not rely on lists being empty.
- The fixture `library` creates connections, questions, dashboards and users through the API as the administrator, whoever `page` is.
- Tests of the same role share a session. A test that signs out or changes a password starts its own with `signIn`.
- Select by role, label or text, and wait with `expect(...)`. The linter refuses CSS selectors and fixed waits.
- Console errors, uncaught exceptions and violations of the content security policy fail the test. If one is part of the test, use `browserErrors.expect(/status of 401/)`.
- `screenshot(page, name)` saves a light and a dark version in `e2e/test-results/<DOCKER_PREFIX>/screenshots`. You can pass that folder to `scripts/publish-screenshots.sh`.
- `mailTo` in `mail.ts` waits for an email and returns it. Everything that Plotgres sends goes to [Mailpit](https://mailpit.axllent.org), a real SMTP server that requires TLS and a password. Only addresses at `example.com` can receive email.
- After 20 failed sign-ins from one address, the server refuses more for a while. A test that fails to sign in on purpose sends an `X-Forwarded-For` header with a random address, as in `session.spec.ts`.

`expectAccessible(page, ready)` in `accessibility.ts` checks a screen with [axe](https://github.com/dequelabs/axe-core), at desktop and phone size, in light and dark mode. `tests/accessibility.spec.ts` does this for the main screens: add new ones there and fix what it finds. If something has to stay, exclude it by rule and place, with the reason next to it. Where axe cannot judge the contrast, the test passes and its output names the place, so check it yourself. Also try each new screen with the keyboard, because axe finds only some of the problems.

### Sample database

`e2e/sample/shop.sql` creates `shop`, a fictional shop with data from July 2024 to June 2026. It is the same on every run, so tests can compare exact values, but "the last 30 days" is empty. Plotgres reaches it at host `postgres`, with or without TLS. `reader` can only read, `writer` can also write, and neither can read `salaries`.

- `customers`, `products`, `orders` and `order_lines` are linked by foreign keys. `customers.referred_by` points to its own table, and `warehouse.returns` has a composite key.
- `events` has 500,000 rows, with a `session_id` that is too large for a JavaScript number. All events of a session have the same customer, or none.
- `monthly_sales` is a materialized view, and `"Kundenwünsche 2025"` has names that need quotes.
- Some values of `orders.note` contain HTML, line breaks or a spreadsheet formula.

Never use `now()` or `random()` there. Changing existing data can break tests that compare values.

## Web app

[Words and writing](writing.md) defines the terms, and how to write texts, buttons and errors.

### Structure

- The folders of `web/src` form layers, and import only from their own layer and those below. `web/layers.js` lists them, and is also the rule with which oxlint checks the imports in `pnpm lint`. Add every new folder there. If a lower layer needs something from a higher one, move that code down, usually to `app`. The few files that break this rule are listed next to the layers. Tests may import everything.
- `make dev` serves a gallery of all components with test data at `/gallery`. Production builds do not contain it. `/status` shows whether the server is ready, without signing in.
- Pages that need the editor, charts or the grid are loaded with `lazy` in `routes.tsx`. The lists and the sign-in are part of the first load. You can import `charts/Chart` freely, but load `results/ResultsTable` with `lazy`.
- `web/loading.ts` joins small modules that several pages share, and limits how many files and bytes a first visit to each kind of page may load. The build fails above the limit. Load a new part with `lazy` if it can come later. Raise the limit only if the part is worth the wait on a slow phone. Background: [ADR 62](adr/0062-files-of-the-web-app.md).
- `routes.tsx` asks who is signed in while the code of the first page loads, and `SessionGate` uses that response, see `api/ahead.ts`. Only the first request does this. The code that draws charts is in `charts/code.ts`, and a dashboard loads it as soon as it knows the kinds of its cards.
- The content security policy forbids inline scripts and all other origins. Inline styles are allowed because the chart and editor libraries need them.
- Production files are compressed during the build. The binary contains the web app only when compiled with `-tags webapp`, so Go tests do not need a web build.
- To check the compiled and compressed gallery under the real content security policy, run `pnpm build:gallery` in `web`. Then build the binary with `go build -tags webapp ./cmd/plotgres`, without running `make build` again.
- pnpm refuses package versions younger than three days. `packageManager` in each `package.json` has the hash of pnpm, which Corepack checks when it builds the image. Dependabot does not update pnpm, so run `corepack use pnpm@<version>` in `web`, `website`, `e2e` and `node`.

### Sign-in and API requests

- `SessionGate` shows the setup or the sign-in instead of the page, at the same address. When a session ends, it asks for the password in a dialog, so the page behind it keeps its state.
- Pages get the user and the API client from `useSession`. The client belongs to that user: if someone else signs in with the same browser, the server refuses its requests and the page switches to the new user. Create clients only with `createApiClient`, because other requests would not notice when a session ends.
- `/sign-in/<provider>` has the button that leads to an identity provider, and `/sign-in/<provider>/callback` receives the response. `/choose-password` is for links to choose a password. All three are outside `SessionGate`. A password link must work no matter who is signed in, so the requests of that page name no user. When a session has ended, a provider opens in another tab, and the original tab notices the new session.
- Hide what the role or access level does not allow, but only as a convenience: the server decides.
- Load data with `useResource` and show it with `ResourceView`, which has the loading and error states. There is no cache and no state library. Data is loaded again when a page opens and when the role changes. After a change to a lower role, the old data is hidden while loading. A 403 or 404 also removes it. If a change is refused with one of these, pass the error to `fail`, so that nothing stays on the screen of someone who may no longer see it.
- Show long lists with `PagedView`, which loads more on request. On the server, `server.Cursor` marks where a page ended.

### Forms and unsaved work

- People continue to work while a request runs, so handle its response through `app/late.ts`. `useLatest` says whether the response still counts, and `settle` keeps fields that were changed in the meantime. `holdFocus` leaves the focus alone if the person has moved on, and `usePageNavigate` does not navigate if they have already left. A form that closes after saving puts its fields in `FormFields`, which cannot be edited while it saves.
- Unsaved questions and unsaved changes to a dashboard stay in the session storage of the tab, see `useKeepDraft` and `session/drafts.ts`. They are removed on saving and discarding, and in every tab on signing out. A sign-out removes only what was written before it. `session/tabs.test.tsx` lists the orders in which tabs can sign in and out.
- If the question or dashboard was deleted or can no longer be edited, `UnsavedQuestion` and `UnsavedDashboard` offer the changes as a new one. If the browser cannot store them, a message says so and they stay in memory until the tab is reloaded.
- Dashboards and other forms also use `useUnsavedChanges` to ask before someone leaves.
- All kinds of questions are saved, restored and deleted by `useQuestionDraft` and `QuestionControls`. `SqlQuestion` and `BuilderQuestion` add only how the question is written.

### Queries and results

- Every query result says what it belongs to: the connection, the SQL or the version of the question, and the values. For a saved question, the server says which version ran. If that is newer than the one on the page, the page loads the question again and shows the rows with it. Only `runs/answer.ts` compares this with what is on the screen. Rows from earlier SQL or values are marked. Rows from another connection, or from another version in a card, are not shown.
- `runs/run.ts` reads every result, including the lines that say what a query is waiting for. Cancelling a query closes its connection, which works with any number of instances.
- A dashboard runs at most 3 cards at once on each connection, and 5 in total, or 6 over HTTP/2. The others wait in the browser, see `dashboards/useCardRuns.ts`.
- Anything that runs, exports or saves with the values of fields goes through `useSettling` in `editor/settling.ts`, and its button has `takesTyped`. This applies what is typed, and waits for lists that depend on it. The action receives the final values. It must use the state of the page at that time instead of the state when the button was pressed.
- The server decides what a builder definition can contain, and `builder/choices.ts` has its response. Do not repeat these rules in the web app. Changes to a definition are functions in `builder/definition.ts`, which keep the sort rules on their columns.
- The builder updates its result after each change, unless the last run was slow or cancelled. In that case it waits for Run. The same applies to unsaved work that was started on a different connection from the selected one, which `isMoved` in its draft indicates. If a query is already slow, a change does not replace it.
- Values from a database are untrusted text. Never build HTML from them. Do not convert numbers either: use PostgreSQL's text, except to position a mark in a chart. `charts/decimal.ts` adds them up exactly, and `charts/format.ts` formats them for the browser's language.
- The server gives the columns of a built question a `title` and a `period` for display, see `internal/builder/headings.go`. Show `headingOf(column)`, and send, save and copy the `name`. `results/readable.ts` and `internal/readable` format the dates of a period, and `results/readableCases.json` has cases for both.
- `results/looks.ts` applies the settings of a table: the columns, the links, colours and formats of cells. `internal/questions/table.go` and `links.go` do the same for reports, files and visitors, and `results/tableCases.json` has cases for both. Every address of a cell comes from `addressOf`, and every link in a cell from `results/links.tsx`.

### Dashboards and charts

- The values of dashboard filters are stored only in the address, and `dashboards/filters.ts` reads them. Filter names have no hyphen, so other settings in the address can use names with one.
- Dashboards are laid out with CSS, and only editing loads react-grid-layout. That library cannot move cards with the keyboard, so `dashboards/layout.ts` does it with the same rules.
- `charts/model.ts` decides what can be drawn. If a chart leaves out, combines or cannot place a value, it says so in a note.
- Names decide the colours of groups and slices, see `charts/colors.ts`. Columns use the colours of the palette in order. Colours that look alike with colour vision deficiency are not given to neighbours, or to any two of up to four series. Names that remain after filtering always keep their colours.
- Bar charts that compare one number between named items are an HTML list, `charts/Bars.tsx`, which needs no ECharts and works with screen readers. The names of slices are a list too.
- `charts/events.ts` decides where a chart shows events, and `events.test.ts` covers the cases around clock changes. A page passes events to its charts with `EventsContext`. `EventLines.tsx` draws them as buttons over the canvas.

### Colours and themes

- Colours, spacing and type come from the variables in `web/src/styles/tokens.css`. Each colour has a light and a dark value. The browser follows the system setting unless the user chose light or dark. `tokens.test.ts` checks the contrast in every theme, and that chart colours can be told apart with colour vision deficiency.
- `tokens.css` has the colours of Butter. For other [themes](daily-use.md#colour-themes), `theme/derive.ts` calculates them from three colours, and `theme/colors.ts` sets them on the root element. A new colour that differs between themes goes into both files, and `tokens.test.ts` compares them. Background: [ADR 47](adr/0047-colour-themes.md).
- Code that draws with colours itself, such as a canvas, reads them again when `useColors` changes.
- The accent can be as dark as the sheet, and in some themes the background of a selected row is only grey. So use `--color-rail-accent` for the accent on the rail, `--color-selected-mark` in addition for a selected row, `--color-accent-outline` around anything filled with the accent, and `--color-selection` for selected text.
- `public/theme.js` runs before the first paint, when nobody knows yet who is signed in. It reads the last colours from local storage and accepts nothing but colours. A page for people who are not signed in needs its address there, and `colors.test.tsx` finds missing ones. `SessionGate` shows the colours of the signed-in user and removes them on sign-out.
- To add a built-in theme, add it to `theme/themes.ts` and `internal/themes/themes.go`, and write a migration for the check of `users.ready_theme`.

### Shell and navigation

- `AppShell` has two layouts: `page` for lists and forms, and `workspace` for screens made of panes, which get the full height and width. Lists of things to open use `ListTable`, one line each.
- The shell consists of a rail, a column beside the page and the line of open tabs, all inside `<main>`. The current tab is the title of the page, so pages put their title, status and buttons there with `PageHeader`. A workspace puts its panes into the column, see `shell/frame.ts`. Without the shell, as in tests of a single page, `PageHeader` shows them itself.
- Below 48rem, which includes a wide window at 200% zoom, `useWide` is false. The navigation is then at the bottom, and the page shows either the query or its result.
- Four backgrounds are used instead of lines: the frame, a quiet sheet, a white sheet or cards, and floating elements. `data-sheet="quiet"` on a part of a page gives its sheet and tab the quiet background, for cards to lie on.
- The shell loads the lists of dashboards, questions and folders once and shares them with `useDashboards`, `useQuestions` and `useFolders`. Actions on an item in a list go through `useItemActions`, whose dialogs load when needed.
- A link to a question or dashboard can be dropped on anything that uses `useDropTarget`. Always provide a way to do the same with the keyboard.
- Open tabs are kept in session storage, and recently opened items in local storage. Both contain only addresses. The names come from the lists, which know what a person may see.
- Declare keyboard shortcuts with `useShortcuts`, list them in `shell/shortcuts.ts`, and show them on their button with `keys`. They do nothing while someone types or a dialog is open.

<a id="the-guides-on-a-clean-machine"></a>

## Test the guides on a clean machine

`make quick-start` follows [installation](installation.md) and [getting started](getting-started.md) on machines with nothing installed. Run it when you change one of the two pages, because pull requests do not. `quick-start.yml` runs it once a week, and you can start it with `gh workflow run quick-start.yml`.

Each machine is a container with its own Docker, so your Docker has to allow `--privileged`. The images are downloaded each time, and a run takes about five minutes.

- Every command comes from the pages. Only the example database is created from `docs/examples/shop.sql` in your working copy instead of the address in the text. `e2e/quick-start/run.ts` defines the order, and what to replace where the text asks for it. The run fails if the text to replace is gone, or if a new example is not used.
- It uses the image `latest`, as readers do: once with Compose, once with an existing PostgreSQL 18, once with a shared database on PostgreSQL 14, and once without Docker, as a systemd service on Debian. Each time it creates a backup, restores it, updates and removes everything.
- These containers are privileged, so they have root access to your computer. The run removes them however it ends, including with Ctrl-C or a closed terminal.
- `make quick-start PARTS=without-docker PROGRAMS=bin/programs` runs a single part, with programs that you built. Without `PROGRAMS`, it uses those of the newest release. The run does not cover the macOS section, so try that on a Mac.

<a id="how-quick-it-is"></a>

## Compare performance

`make measure BEFORE=image AFTER=image` compares two versions of Plotgres, by default the newest release and `plotgres:dev`. It fills each one with 10,000 questions, 500 dashboards and 41 people, and prints a table. It takes about five minutes and removes its containers at the end.

- `PARTS="pages cards crowd turns"` selects what is measured: what a page loads in a browser, how often a card waits for the metadata database, 40 people opening a dashboard at the same moment, and how long a new person waits.
- Compare bytes, page elements, files, round trips and the order of queries: they are the same on every computer. Times are not. For times, both versions take turns `REPEATS` times (5), and you can only compare the two medians of one run.
- Both servers have one CPU. In the part with 40 people, each round trip to the metadata database takes 5 ms longer, as if it were on another machine.
- It uses three ports, starting at `MEASURE_PORT` (8092), and Playwright's browser or the one at `BROWSER_PATH`.

CI does not run it. Instead, `TestCardNeedsFewRoundTrips` limits the round trips of a card, and `TestCardOfVisitorNeedsFewRoundTrips` those of a card for a visitor. If one fails, look for a statement that can be sent together with others: use a `pgx.Batch`, and `store.SendLast` for the last statement of a transaction.

### In the browser

`make measure-browser BEFORE=image AFTER=image` opens a dashboard in Chrome with 24 cards, whose queries take 0.2 seconds each. It takes about two minutes on an idle computer, and several times as long with all parts and more turns: `PARTS="routes start board filter result slow" REPEATS=5`. The table shows the median of `REPEATS` turns (3), with the lowest and highest value in brackets if they differ.

| `PARTS` (`routes board filter`) | What it measures |
|---|---|
| `routes` | JavaScript and styles that the most important pages load on a first visit |
| `start` | Opening the dashboard with an empty cache and again: the transferred JavaScript and styles, and when the first chart, the cards on the screen and all cards are drawn |
| `board` | On a desktop and on a phone: the same times, JavaScript memory, the work of the page, canvases and elements. Then the dashboard is opened and scrolled to its end immediately |
| `filter` | Changing a filter at the top and at the end of the page, and 10 quick changes: how many requests and queries begin, and how many of these PostgreSQL stopped |
| `result` | 20,000 rows as a table and as a chart |
| `slow` | `start` with a CPU that is 4 times slower and Chrome's "Slow 4G" values |

- Bytes, canvases, elements, requests and the order of the cards hardly depend on the computer. "Queries for other cards before the last of these" is the best figure for the order: it counts the queries that ran first although nobody could see their cards.
- Times and memory do depend on the computer. A difference that is smaller than the range in brackets means nothing. Close other programs and raise `REPEATS`.
- The number of started and stopped queries comes from the PostgreSQL log, because a request that the browser cancelled can still run there.

## Known vulnerabilities

CI looks for known vulnerabilities in the Go code, in the packages of `web`, `website`, `e2e` and `node`, and in the image. `scripts/scan.sh` decides what happens:

| Vulnerability | Pull request | Once a week |
|---|---|---|
| Ships with Plotgres, matters and has a fix: Go code that Plotgres calls, or a high or critical one in the `dependencies` of a `package.json` or in the image | Fails | Fails |
| Any other with a fix, for example in a development tool | Warning | Fails |
| Without a fix | Warning | Warning |

If a pull request fails, update the package, in the same pull request or a separate one. If an indirect dependency holds back the update, add an override to `pnpm-workspace.yaml`. To accept a vulnerability that does not affect Plotgres, add it to `.github/scanner/accepted.txt` with a reason and an expiry date. After that date it counts again.

The weekly run (`scan.yml`) checks `master` and the newest published image. It blocks nothing. When it fails, GitHub notifies the person who last changed its schedule. Pushes and releases are not scanned.

If a scan cannot run, a pull request only gets a warning, unless it changes the scanner or something that can break it.

## What CI runs

A new commit in a pull request stops the runs for the previous commit. Every run begins with the check **Plan** and ends with **Required**:

- **Plan** decides from the changed files what runs, and its summary gives the reasons. Most documentation changes need only the website. A file that no rule covers makes everything run. So does every push to `master`, except for the website, which has its own workflow that checks and publishes it if its content changed.
- **Required** passes if every check that the plan selected has passed. It is the only check that the rules of `master` require. Background: [ADR 66](adr/0066-one-required-check.md).

| Check | What it does |
|---|---|
| Lint / Go, Lint / browser tests, Web app | Linting, types, the tests of the web app, and known vulnerabilities |
| Unit tests | Go tests that need no database |
| API tests | The tests of `internal/app`, with a real PostgreSQL |
| Package tests | The tests of all other packages, also with PostgreSQL |
| Browser tests | The [end-to-end tests](#end-to-end-tests), and a few of them again with Plotgres below a path |
| Images, Helm chart, Terraform module, Programs, npm packages | Build and try what people install |
| Website | Builds the website and checks its links. If the change affects the demo, also the demo and its tests |
| Publish | Only on `master` and for a version |

The API and package tests run in several variants. The plain one uses the newest PostgreSQL and the race detector (`-race`), which is slow. "Other schema" means a schema name that needs quotes, with Plotgres below a path. The remaining ones use an older PostgreSQL.

### PostgreSQL versions

Plotgres supports PostgreSQL 14 to 19. Pull requests normally test only the newest:

| Run | PostgreSQL |
|---|---|
| Pull request | 19 |
| Pull request that changes the query builder, the schema browser, foreign tables, how queries run, or migrations | 19 and 14 |
| Pull request that changes `compose.test.yaml` | All |
| Push to `master`, or a version | All. No image is published until they have all passed |
| [Pre-release](#pre-releases) | None, because `master` has passed with all |

- To run all versions for a branch, start CI by hand: `gh workflow run ci.yml --ref BRANCH`.
- A problem with an older version can show up only after the merge. If CI fails on `master`, a workflow opens the issue "master is red", lists the failed jobs and assigns it to the repository owner. It closes the issue once `master` passes again.
- To add a version, add it to `versions` in `scripts/checks/plan.mjs` and its two servers to `compose.test.yaml`. Then update `compose.dev.yaml`, `compose.e2e.yaml` and the scripts that start a PostgreSQL.

### What changes outside

The workflow **Look outside** checks two things once a week that no change of ours would show. It keeps an issue open for each, assigned to the repository owner, and closes it when nothing is left:

- **Versions of PostgreSQL** that are new, or that end within 60 days, from the list on postgresql.org. To support a version after its end, add it to `kept` in `scripts/checks/outside.mjs`.
- **Links** in the documents and on the website that lead nowhere any more. Sites that refuse programs do not count, and are only in the log.

To run a check yourself: `node scripts/checks/outside.mjs postgresql` or `links`, which takes about 3 minutes.

### Change what runs

The rules are in `scripts/checks`, and `make test-checks` tests them.

- A new folder makes everything run until `rules` in `plan.mjs` says what a change in it can break. If a test reads a file from somewhere else, such as a guide, the rules need that too. A test reports most of the missing ones.
- Add a new job to `checks` in `plan.mjs` and to the list of `required`. The job asks the plan with `if: contains(fromJSON(needs.plan.outputs.jobs), …)`. A test fails if one of these is missing.
- The number of parts that a check is split into is set in `plan.mjs`. Each part needs about a minute to start, and GitHub runs at most 20 of our jobs at once.
- New tests need no configuration. `parts.mjs` puts each into exactly one part and balances the parts with `times.json`. The workflow **Times of the checks** updates that file once a week if the parts become uneven. `scripts/update-check-times.sh --print` does it on your computer.
- Workflows that change `master` use `scripts/change-master.sh`, because nobody can push there without the check **Required**.

<a id="their-database"></a>

### The test database in CI

- PostgreSQL runs with `fsync=off` and similar settings, `jit=off` and 300 connections. This is only for tests: a crash destroys the data. `make db-up` has the same number of connections but keeps its data safe, so tests are slower there. If that is a problem, start a PostgreSQL with the settings in `compose.test.yaml` and set `PLOTGRES_TEST_DATABASE_URL`.
- PostGIS comes from the `postgis/postgis` images. `compose.test.yaml` pins them by digest, and Dependabot updates the digests. A new version of PostGIS or PostgreSQL has to be set by hand.
- Each package runs 8 tests at once, because they spend most of their time waiting.
- The same tests can take almost twice as long on another GitHub machine, and `timeout-minutes` leaves room for that. If jobs come close to the limit, look for waiting tests with `go test -json` before you raise it.

If GitHub shows a job in progress although the run is complete and all steps of the job are done, GitHub missed the end of the job. Run the workflow again.

## Website

The public website, <https://plotgres.com/>, is built from `website` with [Astro Starlight](https://starlight.astro.build). Its documentation is the Markdown in `docs`, so write for both GitHub and the website.

`make site-dev` shows the website at http://localhost:5200/ and follows your changes. Only the search needs a full build. Run `make site-check` before pushing, because renaming any file can break a link. A push to `master` that changes the website or its content publishes it.

- Start each file with one `#` heading, followed by a comment with a `title:` and a `description:` for search results and the browser tab. GitHub hides the comment. See the first lines of any file for an example. Write both for someone who has a question and does not know Plotgres, describe only what is on the page, and use complete sentences. If the title does not contain "Plotgres", the build adds the name at the end. `make site-check` checks that both are unique, and their lengths.
- Link to other files with relative paths, including source files: `[config.go](../internal/config/config.go)`. The build fails if the file does not exist.
- Mermaid diagrams are drawn during the build. An `accTitle:` line describes the diagram for people who cannot see it. Flowcharts and state, sequence, class and entity relationship diagrams work.
- Add new pages to `website/sidebar.ts`. The build fails if one is missing. That list also decides what is in the sitemap, `llms.txt` and the structured data. The address of a page never changes later, so choose the file name carefully. Files in `docs/adr` and `docs/research` stay on GitHub, and links to them lead there.
- Give each code block its language. `make site-check` parses `sh`, `yaml` and `json`. Write "Save this as `compose.yaml`" before a Compose file, and `docker compose config` checks it. An override is checked together with the file that it extends.
- `docs/guides` answers questions that people also have without Plotgres. Each guide has something that readers can use without it. Try its SQL and commands on PostgreSQL 14 and 19, and link facts about other products to their source. Do not add pages that only repeat another one in different words for search engines.
- Programs can read each page as Markdown by adding `index.md` to its address. `llms.txt` lists all pages, [as proposed](https://llmstxt.org), and `llms-full.txt` has the full text of the pages for users.
- The website allows no requests to other hosts: no remote fonts, images or scripts.

### The demo

<https://plotgres.com/demo/> runs all of Plotgres in the browser: the server as WebAssembly, and PGlite instead of PostgreSQL. Background: [ADR 15](adr/0015-demo.md).

```sh
make demo site
make demo-test
make demo-up
```

The first command builds the demo and the website around it. The second tests it in Chrome, or with `DEMO_BROWSERS="firefox webkit"` in other browsers that Playwright has installed. The third shows it at <http://localhost:8091/demo/>.

- `internal/demo` connects the server with JavaScript. `web/demo` has the page, the workers and the sample data: the shop (`shop.sql`), its support tickets (`support.sql`), the example questions (`example.ts`), and two people who see different rows (`people.sql` and `people.ts`). `bridge.ts` lets the shop read the support data, instead of `postgres_fdw`. In the web app, only `web/src/demo.ts` knows about the demo.
- If an API change breaks what `example.ts` sends, the test fails: update it there.
- A request must not take a second connection to the metadata while it holds one, for example by using the pool inside `store.InTx`. The demo has only one connection and would wait forever.
- What visitors created stays in their browser when a new version is published, and migrations run there as in any installation. If the SQL of the databases, `support.ts`, `example.ts`, `people.ts` or the major version of PostgreSQL in PGlite changes, their demo starts from scratch, because old questions or files may no longer fit. `storeMark` in `web/demo/vite.config.ts` decides this.
- The first dashboard leads visitors through three steps. `demo.spec.ts` follows them with mouse, touch and keyboard, and `shop.test.ts` checks what the text says about the data.
- `support.sql` generates tickets with patterns to find, such as a product that often breaks. A test recalculates the numbers of the questions from the individual tables.
- The demo is built without a few large parts that visitors cannot reach, see `internal/app/heavy.go`. If you change what other code calls there, change `heavy_js.go` too. `make demo` prints the size of each file.
- At the end, `make demo` opens the demo in Chrome, or in the Chromium that `CHROME` names, and takes the pictures that visitors see while it loads. `website/scripts/demo-pictures.ts` waits for a figure and two charts of the first dashboard by name.
- `renew.js` reloads the page if a visitor still has an old one whose files are gone. `e2e/demo/server.ts` can simulate that.
- `web/demo/licences.ts` publishes the licences of everything in the demo as `licences.txt`, including the parts that it shares with [the program](#programs-without-docker). The build fails if a package has none, also for packages inside the JavaScript of PGlite. It cannot detect libraries inside PGlite's WebAssembly or copied into its source, so check the list `insidePGlite` when you update PGlite.

### The examples of charts

The page [Chart examples](chart-examples.md), its pictures and the folder **Chart examples** in the demo all come from the files in [`docs/examples/charts`](examples/charts). They have the format of [Git sync](files.md). To add an example:

1. Write `questions/<id>.yaml` for the shop in `web/demo/src/shop.sql`. No other question of the demo may have the same name. If you need more data, add a table to the shop without `random()`, or everything after it changes.
2. Put the question on a dashboard in `dashboards`.
3. Add a section to `docs/chart-examples.md` with the picture `images/charts/<id>-light.webp` and a link to `https://plotgres.com/demo/?example=<id>`. For a question in SQL, also add an empty `sql` block. `make chart-examples` fills it, and updates it when the SQL changes.
4. Run `make site-images` and commit the two new pictures.

`make site-check` reports what is missing on the page. `TestChartExamples` applies the files and runs every question, and `e2e/demo/chart-examples.spec.ts` opens the dashboards in the demo. The demo creates the examples through the API, because `plotgres apply` would slow down its first start.

If a picture in `docs` ends in `-light.webp` and there is one that ends in `-dark.webp`, the website shows the one that fits the reader's theme.

<a id="its-pictures"></a>

### Website screenshots

The screenshots of Plotgres are taken again whenever the website is published, from a container with the same code. `make site-images` does the same on your computer. It needs Docker and Google Chrome.

- `scripts/website-images.sh` starts Plotgres as described in [installation](installation.md#with-a-new-postgresql), with the [example](getting-started.md#the-example) of the guide, and removes both afterwards. The commands and the Compose file come from these pages, so it also notices mistakes in them.
- `website/scripts/images.ts` creates the questions and the dashboard, also with the data and SQL of two of the guides, and defines what each screenshot shows. If a page does not show what it should, the script fails and the website is not published.
- `make site-images SITE_IMAGE=ghcr.io/sealos/plotgres:latest` uses an existing image.

`docs/images` has the screenshots for people who read the guides on GitHub, and for websites that you build yourself. They can be older. Commit new ones when the interface looks different. The README shows the one from the website.

## Screenshots in pull requests

A pull request that changes the interface shows it in its Artifacts tab. Put the images or short videos in a folder outside the repository, then run:

```sh
gh extension install github/gh-pr-artifact # Once.
scripts/publish-screenshots.sh <pull request> <folder>
```

- Name pairs `sign-in-before.png` and `sign-in-after.png`, or `sign-in-light.png` and `sign-in-dark.png`, to show them side by side.
- Running it again replaces the artifact, so publish again after changing the interface.
- The repository is public. Use only made-up data, and check every image for real names, addresses and hosts first.

<a id="updates-of-dependencies"></a>

## Dependency updates

Dependabot proposes updates every week for Go modules, npm packages, images and GitHub Actions. A version must be at least 3 days old, unless it closes a known security hole.

Minor and patch versions, including steps such as 0.4 to 0.5, are merged automatically once the check **Required** has passed. These updates wait for a maintainer:

- major versions, which come one by one
- GitHub Actions, because GitHub does not let a workflow change workflows
- updates to which someone added a commit

Automatic merges change `master`, but never publish a release. GitHub starts no other workflow after such a merge, so `edge` and the release pull request are updated with the next change that a person merges.

## Container images

CI publishes images for amd64 and arm64 to `ghcr.io/sealos/plotgres`, after all other checks have passed.

| Tag | Contents |
|---|---|
| `latest`, `1.2.3`, `1.2` | Releases, see below. |
| `edge` | The newest commit on `master`. It may be broken or change its database schema in ways that need a fresh database. |
| `sha-<commit>` | One commit on `master`. Commits that follow each other quickly may be skipped. |

Each image comes with a list of its contents and a record of how it was built. Images, charts and [programs](#programs-without-docker) are also signed by the workflow that built them. See [how to check them](security.md#check-what-you-install).

## Programs without Docker

`scripts/build-programs.sh` builds archives for Linux on amd64 and arm64 and for macOS on arm64, and the file `SHA256SUMS`. Each archive has the program, the licences and `cmd/plotgres/README.txt`.

The script uses the `Dockerfile` of the image, so the Linux program is byte for byte the one in the image. `push-image` compares them. Both need the same kind of processor, because Brotli compresses the web app slightly differently on ARM. Builds are reproducible: the build images are pinned by digest and the archives use the time of the commit, so the same commit and version always give the same archive.

`plotgres version` prints the version. It comes from the build argument `VERSION`, the tag. Everything that is not a release says `development`.

The job `programs` builds the archives, and `try-programs` starts the Linux ones, each on its own architecture. They run in an otherwise empty container, through setup, sign-in and one question, with the newest PostgreSQL and, when CI tests older versions, also with the oldest. The macOS program is not tested in CI. **Try it on your own Mac before a release**, with `scripts/test-program.sh`. It has no Apple certificate and is not notarized, see [installation](installation.md#macos).

### Licences of dependencies

The image and the archives contain `THIRD-PARTY-LICENSES.txt`. `scripts/go-licences.sh` writes the part for Go and the modules in the program for that platform, and `web/licences.ts` the part for the packages in the web app. The demo uses both too.

The build fails if something has no licence, or one that is not on the short list in these two files. The list allows licences that only require including their text and the file `NOTICE`. Before you add another one, read what it requires: MPL-2.0, for example, also requires a way to get the source.

## npm packages

[In a Node.js application](node.md), Plotgres runs as a native Go program that the package starts as a child process. Where that isn't possible, it runs as WebAssembly in a worker thread. [ADR 64](adr/0064-in-a-node-process.md) explains the design.

`node/packages/core` contains the server and two forms of the handler: `node.ts` for Node's request and response, and `web.ts` for the web standard ones. Both use `exchange.ts`. `choice.ts` decides whether the program or the WebAssembly runs, `program.ts` starts the program, and `worker.ts` is the thread for the WebAssembly. They all exchange the messages defined in `messages.ts`, so a new kind of message has to be handled in both, and in `internal/nodepipe` and `internal/nodehost`. The other packages are thin adapters for one framework each, without dependencies.

The packages with the programs, such as `@plotgres/linux-x64`, have no source folder. `node/scripts/pack.ts` creates them from the archives of `scripts/build-programs.sh`, so they contain the same binaries as the release. The packages start the binary with the hidden command `in-node`. It talks to Node over standard input and output, opens no port and exits when Node does. Nothing else in the server may write to standard output, because that would break the connection.

When you change the server, keep in mind:

- Every outgoing connection has to go through `internal/sockets`, because Go's `net` package can't reach the network in WebAssembly. Use a `pgdial.Dialer`, which does this. An `http.Client` without a dialer fails there, so a missing check doesn't go unnoticed.
- The build tag `nodehost`, together with `GOOS=js`, selects the files for Node: `node_js.go` in `cmd/plotgres` and `internal/sockets`. Without the tag, `GOOS=js` builds the demo. A test checks that no other program contains either.
- Add new settings to `node/packages/core/src/settings.ts` too, or a test fails.

`scripts/build-packages.sh VERSION FOLDER` builds all packages with the same version as Plotgres, each in its own folder. It also builds the programs, unless you pass folders that already contain them. `order.txt` lists the packages in the order in which they can be published.

`make test-packages` installs the packed files into an empty folder with npm. It runs a small application for each framework there, all with the same check (`node/test/check.ts`). `whole.test.ts` covers everything that Plotgres connects to, and `program.test.ts` covers how the program starts and stops, and what other users on the machine can see of it.

- `next.test.ts` and `nestjs.test.ts` run only when you ask for them, because they install hundreds of packages: `make test-packages TESTS=next.test.ts`.
- Put `TEST_PATH=` in front to test at the root of the host, or `TEST_RUN_AS=webassembly` to test the WebAssembly.
- `KEEP=1` keeps the folder with the installed packages, so that you can inspect it.

`make test-packages-systems` installs the core package in containers, including the setups that tend to cause problems: Alpine, pnpm, Yarn with Plug'n'Play, without optional dependencies, with a `node_modules` folder copied from a Mac, and as another user. Set `PLATFORM=linux/amd64` to choose the architecture. `node node/test/measure.ts` compares the packages with the standalone program.

CI also tests the packages on Windows Server with the PostgreSQL of that machine. The workflow `npm-on-mac.yml` tests them on an Intel Mac once a week, or when you start it by hand.

### Publish on npm

The workflow `npm.yml` publishes the packages. At the end of a release or [pre-release](#pre-releases), CI starts it with the packages that it has tested. To publish a version of only the packages before a release, start it on `master`:

```sh
gh workflow run npm.yml -f version=v1.2.0-beta.1
```

It builds and tests the packages first. People get such a version with `npm install @plotgres/express@next`, and a normal install never picks it up. If something fails halfway, choose **Re-run failed jobs** in that run. It publishes the rest of the same build and leaves alone what is already there. A new run on a newer commit refuses to complete a version that another build began.

There is no npm token. Each package trusts this workflow in this repository, in the environment `npm`, which only `master` and version tags can use. A new package has to be published by hand once, before it can trust the workflow:

```sh
npm trust github @plotgres/NAME --file npm.yml --repo Sealos/plotgres --env npm --allow-publish
```

## Go package

[In a Go application](go.md), Plotgres is an `http.Handler`. `go` is a second module with the options and the documentation of the package, and `internal/app/embedded.go` has the start, the end and what each request needs in the server of someone else. [ADR 69](adr/0069-in-a-go-program.md) explains the design.

When you change the server, keep in mind:

- Start goroutines and timers with `guard.Of(ctx).Wrap(…)`, or a panic in one ends the application. `TestEveryGoroutineHasAGuard` fails if one has no guard.
- Don't change anything that exists once in a process, such as the default logger, environment variables or `http.DefaultClient`.
- A limit in the `http.Server` of `internal/server` doesn't count there. Set it for each request in `internal/server/guest.go`, or add it to [the guide](go.md#limits-of-your-server).
- After changing `go.mod`, run `go mod tidy` in `go` and `go/examples` too.

`go/examples` is a third module, so that the frameworks are no dependencies of the package. Every piece of code in the guide has to be there as well, and a test compares them.

`go/webapp` only has a page that says that the web app is missing. `scripts/go-package.sh VERSION WEB-APP LICENCES` creates the commit of a release, which contains the built web app and needs the main module in the same version. The commit is on no branch, and the tag `go/VERSION` points to it. CI makes one for [each release](#what-happens-when-a-version-is-released) and [pre-release](#pre-releases), with the same built web app as in the programs. Compared with the tag `VERSION`, only that web app, its licences, `go/go.mod` and `go/go.sum` differ, and `.github/workflows` is missing.

**Never move or delete a tag `go/VERSION`, and never push one by hand.** The proxy and the checksum database of Go keep the first commit that they see, so a mistake needs a new version. That is why `scripts/publish-go-package.sh` checks everything again before it pushes. `make test-go-package` does the same in a copy of the repository, then fetches the package from there into a new program and signs in.

## Releases

Pull requests are squashed, and their title becomes the commit on `master`. It starts with a type, which CI checks:

| Title | Effect on the next version |
|---|---|
| `fix: keep filters after a refresh` | Patch |
| `feat: add pivot tables` | Minor |
| `feat!: require PostgreSQL 15` | Major, or minor before version 1.0. Explain what to do in the pull request. |
| `docs:`, `refactor:`, `test:`, `build:`, `ci:`, `chore:`, `perf:` | `perf` is a patch, the others have none |

Write titles for the people who read the changelog. After each merge, release-please updates a pull request with the next version and its changelog. It also sets the version of the Helm chart and the Terraform module, which is always that of Plotgres, and the version numbers in the documents that `release-please-config.json` names. Merging that pull request [releases the version](#what-happens-when-a-version-is-released).

### When you release

1. Check that the last CI run for `master` is green. It has built the same programs and started those for Linux. Try the macOS program on a Mac: `scripts/build-programs.sh development FOLDER darwin/arm64`, then `scripts/test-program.sh FOLDER/plotgres_darwin_arm64.tar.gz development 18`.
2. Approve the checks of the release pull request on GitHub. They wait for a maintainer because a workflow created the pull request. Read its changelog and merge it.
3. In **Actions**, the run **Release** must be green after a minute, and a **CI** run for the tag must have started. The releases page has one draft, which only people with write access can see.
4. CI takes about 20 minutes. If a job fails, read its error and see the table below.
5. When it is green, check the release: it says **Immutable** and **Latest**, and has four files and the sizes of the images. Try one: `gh release download v1.2.3 --pattern 'plotgres_linux_amd64.tar.gz'` and the [command for the signature](security.md#check-what-you-install).

### What happens when a version is released

GitHub locks the files of a release when it is published, so the release stays a draft until everything is attached, as [GitHub recommends](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases).

| | Step | If it fails |
|---|---|---|
| 1 | `release.yml`: release-please creates the tag and the draft with the changelog, and starts CI for the tag | If the release-please step failed, run the job again soon, because the next push to `master` also runs release-please. If there are two drafts afterwards, delete one. If only starting CI failed, running the job again does nothing, so start CI yourself: `gh workflow run ci.yml --ref v1.2.3` |
| 2 | `ci.yml`: all checks, as for `master`. `programs` builds the archives, and `try-programs` starts them | Nothing is public. Run the failed jobs again |
| 3 | `push-image` uploads the images without a version, and refuses a tag that is not on `master` | The same |
| 4 | `find-draft` has looked for the draft, right at the start. `attest-programs` signs the archives, and checks the signatures with the command from the installation guide | The same |
| 5 | `attach-programs` uploads the archives to the draft, downloads them again and compares them | The same. It replaces existing files |
| 6 | `publish` signs the images and gives them their versions, including `latest`. **From here on, the version is public as an image** | Run the failed jobs again. The version of an image is set last, so an image that has one is complete and stays |
| 7 | `publish-chart` signs and publishes the chart to `oci://ghcr.io/sealos/charts/plotgres`. `publish-image-sizes` writes the sizes of the images into the draft | Run the failed jobs again |
| 8 | `publish-release` checks the tag and the files again, and publishes the draft | Run the failed job again. The release is still a draft, and complete |
| 9 | `start-benchmark` starts the [benchmark](benchmarks.md#the-runs) for the tag. The release does not wait for it | Nothing is missing. Start it by hand with `gh workflow run benchmark.yml --ref v1.2.3` |
| 10 | `prepare-go-package` has made the commit of the [Go package](#go-package) after step 3, fetched it from a local repository and signed in to the example with it. `publish-go-package` checks what the commit changes and pushes its tag `go/v1.2.3`. **Go keeps this commit for ever** | The release is complete without it. Run the failed jobs again. If the tag is there already with the same contents, that is fine |
| 11 | `check-go-package` runs `go get` as people do, through the proxy and the checksums of Go | The tag stays as it is. Run the job again later if the proxy didn't answer. If the package itself is broken, release the next version |

To run the failed jobs again, use **Re-run failed jobs** on the page of the run. This works for 30 days, and as long as the archives of the run are kept. After that, or if in doubt, `gh workflow run ci.yml --ref v1.2.3` starts from step 2. Anything already published stays as it is.

Keep these details in mind when you change the release workflows:

- GitHub refuses a tag from a workflow if the commit has other workflow files than `master` at that moment. The commit of the Go package comes minutes later, so it has none at all.
- release-please needs a tag, but GitHub [creates none for a draft](https://github.com/googleapis/release-please/blob/main/docs/manifest-releaser.md). Without it, the next changelog would contain every change since the beginning, and CI could not run for the tag. `release-please-config.json` therefore has `force-tag-creation` next to `draft`: the tag is created first, then the draft. If the tag already exists, a second attempt continues with the draft.
- A tag created by a workflow does not start CI. `release.yml` uses `workflow_dispatch`, for which [GitHub makes an exception](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow).
- GitHub accepts several drafts for one tag. This can happen if release-please fails between creating the draft and labelling its pull request, because the next run, even one for a push to `master`, creates another draft. `scripts/release.sh` then stops and prints their addresses. Delete all but one, keep the tag, and run the failed jobs again.
- The [REST API](https://docs.github.com/en/rest/releases/releases) shows drafts only in the list of releases, and only to a token with write access. The jobs that need the draft therefore have `contents: write`, and those that sign do not.
- The tag is not locked until the release is published, so the last step compares it with the commit that was built.

`node scripts/test-publish-go-package.mjs` does this for the tag of the Go package, with local repositories. `node scripts/test-release.mjs` tests `scripts/release.sh`, `scripts/pre-release.sh` and `scripts/next-pre-release.mjs` against a mock of GitHub. CI runs it, because the scripts themselves run only for releases and pre-releases.

### The update from the last release

`scripts/test-update.mjs` installs the last released image, gives it two users, a connection, a question, a dashboard and an alert, and starts the new image with the same database. It then checks:

- Everything is as it was, the question returns the same rows, and both users can sign in.
- With a missing or invalid setting, the new version doesn't start, names the setting and leaves the database as it was.
- If the first start has a different encryption key, the new version updates the tables but can't read the password of the connection. With the right key, everything works.

CI does this with PostgreSQL 14 and 19 for the amd64 image, in the release pull request as well. If a new feature stores something in a new way, add an example to `fill`, but only once the last release has the feature.

### If a release cannot be completed

CI for a tag uses the files of the tag, so running a job again does not help if the mistake is in the repository. What to do depends on the step:

- **Before step 6**, give up this version: delete the draft, keep the tag, fix the mistake on `master` and release the next version. Never move the tag.
- **If `publish` or `publish-chart` cannot succeed**, give up the version in the same way. Images that already have the number stay, but nothing announces them. `latest` can point to them until the next version is out, so do not wait long with that release.
- **If only the sizes or `publish-release` cannot succeed**, everything is there, so finish the version from your computer, on the newest `master`. `scripts/publish-image-sizes.sh v1.2.3` writes the sizes, and `scripts/release.sh publish v1.2.3 <commit>` publishes the release. The commit is the one that CI built: `gh run list --repo Sealos/plotgres --workflow ci.yml --branch v1.2.3 --json headSha,conclusion,url`. Compare it with the merge of the release pull request on `master`. You can also write the sizes later, because GitHub does not lock the release notes.

Versions come only from the release pull request, and [pre-releases](#pre-releases) from their workflow. A tag pushed by hand has no draft, so `find-draft` fails, and CI signs and publishes nothing. If the tag is on `master`, its images are uploaded without a version, as for every commit.

### Pre-releases

A pre-release lets people try what is on `master` before it is released. After a green run of CI on `master`, the workflow **Pre-release** publishes that commit as the next one, such as `v1.2.0-beta.3`, if there is a fix or a feature since the version before.

`scripts/next-pre-release.mjs` decides, and its summary in the run gives the reason:

- **A fix or a feature** is a commit whose title starts with `fix` or `feat`, also with a scope or `!`. Everything else gets no pre-release by itself, because npm keeps every version for ever. All commits since the last published version count, and a release that was given up was never published. One that CI is still publishing counts too. So if a feature and a document are merged close together, and GitHub drops the run of the feature, the commit of the document gets the pre-release.
- **The version** is that of the release pull request. The number at the end goes up, and starts at 1 for a new version. If somebody chose a higher version, such as `v1.2.0-rc.1`, it goes on from there with `v1.2.0-rc.2`.
- **Other workflows** on `master` since the commit: it gets none, because GitHub would refuse the tag. The next green run makes it.
- **A release** gets none, and neither does a commit that a release or a newer pre-release already contains.

To choose a version yourself, open **Pre-release** in **Actions**, choose **Run workflow** and enter it, or run:

```sh
gh workflow run pre-release.yml -f version=v1.2.0-rc.1
```

It takes the newest commit of `master` for which CI succeeded. To choose another one, add `-f commit=` with all 40 characters. It must already contain this workflow. The version ends in `-alpha.1`, `-beta.1` or `-rc.1`, and must be higher than all before. Its commit can't be older than that of the last one.

In both cases, `scripts/pre-release.sh` creates the tag and a draft marked as a pre-release, with a list of the pull requests since the version before. It then starts CI for the tag, which publishes the same as [for a release](#what-happens-when-a-version-is-released): signed programs, images, the Helm chart, the npm packages and the Go package. The version is inside the programs, so they are built again. CI tries only them and the installation of the packages, because `master` has tested the rest with the same sources. If GitHub doesn't confirm that, everything runs.

If the workflow or CI fails, run the failed jobs again: the commit keeps its version, and what is already published stays. You can also leave it, because the next pre-release has a new number and contains the same changes. Its tag and draft then remain.

People get a pre-release only if they ask for it:

| | Pre-release | What stays at the last release |
|---|---|---|
| Image | `ghcr.io/sealos/plotgres:1.2.0-beta.1` | `latest` and tags such as `1.2` |
| Helm chart | `--version 1.2.0-beta.1` | An installation without `--version`. CI sets the version when it packages the chart, so `Chart.yaml` keeps that of the last release |
| Programs | The files of the pre-release on GitHub | **Latest** on GitHub, and addresses with `releases/latest/download` |
| npm | `@plotgres/express@1.2.0-beta.1`, or `@next`, the highest pre-release. Until the next one, it stays behind a new release | An installation without a version |
| Go | `go get github.com/Sealos/plotgres/go@v1.2.0-beta.1` | `go get` without a version. Only as long as no release has the package, Go takes the newest pre-release |
| Terraform module | `plotgres_version = "1.2.0-beta.1"` | The default version |

The next release does not depend on pre-releases. release-please looks for the version in `.github/release-please-manifest.json`, which a pre-release does not change, so the changelog has everything since the last release. `scripts/test-changelog.mjs` tests this with the same release-please. The website and the benchmark ignore pre-releases too.

A pre-release can contain migrations, and there is no way back to an older version except a backup. Don't change a migration once it is in a pre-release.

<a id="what-never-changes"></a>

### Published versions are immutable

GitHub locks the tag and the files of a release, but not its notes. CI refuses to replace an image or chart that has a version number, and publishes a version only if its tag points to a commit on `master`. To correct a release, publish the next one. Only `latest`, `edge` and tags such as `1.2` move, always forward. To pin an image permanently, use its digest.

### Repository settings

The repository needs these settings on GitHub:

- Releases are immutable.
- GitHub Actions may create pull requests. Otherwise there is no release pull request.
- Squash commits take the title of the pull request. Otherwise a pull request with a single commit takes the title of that commit, and can be missing from the changelog.
