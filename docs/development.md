# Development

<!--
title: Work on the code of Plotgres
description: How to build, test and change Plotgres: the commands, the layout of the code, the rules for routes and migrations, and how a release is made.
-->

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
| `make e2e-up` | Runs Plotgres with sample data and accounts. See [end-to-end tests](#end-to-end-tests) |
| `make e2e` | Runs the browser tests in a new environment |
| `make smoke-test` | Builds the container image and tests it against a fresh PostgreSQL |
| `make import-examples` | Tests the [import](#import-from-other-products) with a real Metabase and Redash |
| `make quick-start` | Follows the [installation](installation.md) and the [first steps](getting-started.md) with the released image, see [below](#the-guides-on-a-clean-machine) |
| `make measure BEFORE=image AFTER=image` | [Compares two versions](#how-quick-it-is) with a large library and many people |
| `make benchmark` | Measures what Plotgres needs, beside its last release or beside other products. See [benchmarks](benchmarks.md) |
| `make programs VERSION=v1.2.3` | Builds the [archives of a release](#programs-without-docker) into `bin/programs` |
| `make site` | Builds the public website. See [Website](#website) |
| `make site-check` | Builds the website and checks its links, anchors, examples and settings, and that it loads nothing from other hosts. Needs Docker Compose for its examples |
| `make site-images` | Takes [the pictures of the website](#its-pictures) from a container |
| `make packages VERSION=v1.2.3` | Builds [the npm packages](#npm-packages) into `bin/packages`. `make test-packages` tests them, `make test-packages-systems` installs them on several systems, and `make check-node` checks their JavaScript |
| `make demo` | Builds [the demo](#the-demo), which `make site` then includes |
| `make scan-go`, `make scan-packages`, `make scan-image` | Look for [known vulnerabilities](#known-vulnerabilities) |
| `make lint-chart` | Checks the Helm chart without a cluster. Needs Helm |
| `make test-chart` | Installs the chart with a new image into a new kind cluster, and deletes the cluster. Needs Helm, kubectl and kind |
| `make test-terraform` | Checks the Terraform module and its examples without a cluster. Needs Terraform, or OpenTofu with `TERRAFORM=tofu` |
| `make oidc-up`, `make saml-up` | Start an identity provider for `make test-integration`, or to [try one](#sign-in-providers) |
| `make db-down` | Stops the development PostgreSQL and keeps its data |
| `make clean` | Removes build output and every development container, volume and cache |

`make dev` passes every `PLOTGRES_` variable of your shell to the server, except the listen address and the encryption key.

Variables, for example `make dev PLOTGRES_DEV_PORT=9000`:

| Variable | Default | Meaning |
|---|---|---|
| `PLOTGRES_DEV_PORT` | 8080 | Host port of the server |
| `PLOTGRES_DEV_WEB_PORT` | 5173 | Port of the web app |
| `PLOTGRES_DEV_DB_PORT` | 54329 | Host port of PostgreSQL |
| `PLOTGRES_DEV_OIDC_PORT` | 5556 | Host port of the identity provider |
| `PLOTGRES_DEV_SAML_PORT` | 5557 | Host port of the one with SAML |
| `DOCKER_PREFIX` | `plotgres-dev` | Prefix of containers and volumes: lower-case letters, digits, hyphens and underscores, but not `_e2e` at the end. Change it, and the five ports, to run two checkouts side by side |
| `JOBS` | 4 | Parallel jobs of `make check` |

## Layout

| Path | Contents |
|---|---|
| `cmd/plotgres` | The program: reads the configuration, connects the packages, runs the server or the health check |
| `internal/auth` | Setup, sign-in, sessions and users |
| `internal/signin` | What sign-in providers of every protocol share: the sign-in that a browser started, requests to the provider, the rule for emails |
| `internal/oauth` | What an application may ask for that people connect to the MCP server by signing in, and who it is |
| `internal/openid` | Signing in through Google, Microsoft and other providers with OpenID Connect |
| `internal/saml` | Signing in with SAML 2.0 |
| `internal/delivery` | Messages to people: the table, retries and the list. Independent of email |
| `internal/email` | Sends messages with SMTP, shows its settings and tests them |
| `internal/slack` | Sends messages to channels of Slack, and stores, shows and tests its settings |
| `internal/webhooks` | Sends messages to Microsoft Teams and to webhooks, and stores, shows and tests their addresses |
| `internal/sqlhelp`, `web/src/sqlhelp` | The AI SQL assistant: the settings, what is sent, the limits, and the dialog |
| `internal/outbound` | The HTTP client of every channel, with the policy for addresses, and errors without addresses |
| `internal/config` | Environment variables and their validation |
| `internal/access` | The access level of a user on a connection. Every handler that touches one asks it |
| `internal/groups` | Groups of people that are made in Plotgres: who is in them, and what they give |
| `internal/connections` | Stored connections, their tests and grants |
| `internal/parameters` | `{{name}}` in SQL, and the validation of values |
| `internal/readable` | Dates of periods in words, for messages |
| `internal/richtext`, `web/src/richtext` | The part of Markdown that texts on dashboards can have. Both have the same rules, and their tests read the same `cases.json` |
| `internal/timeline` | Whether a result is a time series, and which of its rows is the latest. `web/src/results/timeline.ts` has the same rules |
| `internal/library` | Folders and tags of questions and dashboards, and what is done with several of them |
| `internal/events` | What happened, for charts over time: written events, questions that give some, and which ones visitors see |
| `internal/questions`, `internal/dashboards` | Saved questions and dashboards |
| `internal/lists`, `web/src/pasted` | Lists that people paste, to use them like tables: reading the text, storing it, and which one a name means. `web/src/lists` is about the lists of values of parameters |
| `internal/versions` | Keeps what they were before each change |
| `internal/runs` | Running queries over HTTP, exports to files and the history |
| `internal/xlsx` | Writes a workbook of Excel, row by row |
| `internal/audit` | Audit events: recording and listing them |
| `internal/retention` | The job that deletes old records |
| `internal/paging` | The pages of long lists, the newest entries first |
| `internal/jobs` | Work on a schedule: when, as whom, retries and history |
| `internal/results` | Schedules of questions, and their stored results |
| `internal/alerts` | Alerts on the results of questions: conditions, checks and their messages |
| `internal/reports` | Scheduled reports of dashboards: what they have, and their messages |
| `internal/pictures` | Draws charts as PNG for emails. `internal/reports` decides what they show |
| `internal/recipients` | To whom alerts and reports go |
| `internal/themes` | The colour themes that people made, and which one they use |
| `internal/tokens` | Access tokens: who makes them, the settings, the limits, and whose request it is |
| `internal/publicapi` | The versioned API for programs, and its OpenAPI description |
| `internal/mcp` | The MCP server, and its tools |
| `internal/sharing` | Public links, and dashboards in other sites: the settings, links, keys and embeds, and what visitors can ask for |
| `internal/store` | Metadata database: connection pool and migrations |
| `internal/catalog` | What a connection's role can read: tables, columns, types, keys, the cache of it and its routes |
| `internal/files` | [Files](files.md) with questions, dashboards, connections and more: how they are written and read, the export, and what applying them does |
| `internal/importing` | Import from Metabase and Redash: a reader for each, and the plan that both share |
| `internal/foreign` | Combining databases: the SQL for `postgres_fdw` and its check |
| `internal/builder` | Turns the definition of a visual question into SQL |
| `internal/server` | HTTP: routes, access policies, middleware, web app files |
| `internal/secret` | Encryption of connection passwords and stored results |
| `internal/pgdial` | Connections to data servers: allowed addresses, SSH tunnels, TLS and error categories |
| `internal/query` | Runs SQL on data servers: pools, limits, streaming, cancellation and the check of the role |
| `internal/testdb` | A database for each integration test |
| `internal/store/storetest` | The same with every migration, for tests that need metadata |
| `internal/demo`, `web/demo` | The demo in the browser. See [the demo](#the-demo) |
| `node`, `internal/nodepipe`, `internal/nodehost` | Plotgres in a Node.js application, as a program and as WebAssembly. See [the npm packages](#npm-packages) |
| `internal/afterwards` | Counts the work that goes on after an answer, for hosts that stop the process |
| `internal/jshost` | Passes requests from JavaScript to the HTTP server. The demo and the npm packages use it |
| `internal/sockets` | Opens every connection to the outside, with the operating system or with Node |
| `internal/testsmtp` | An SMTP server for tests, which can also misbehave |
| `internal/testslack` | The same for Slack, and with other hosts for Microsoft Teams and webhooks. No test may reach the real one |
| `internal/testssh` | The same for SSH tunnels |
| `e2e` | End-to-end tests and the sample database |
| `charts/plotgres` | Helm chart |
| `terraform` | Terraform module that installs the chart, its examples and tests |
| `web` | React app, and the Go package that embeds its build |
| `web/src/ui` | Core components: buttons, fields, dialogs, menus, states |
| `web/src/shell` | Navigation, user menu and page header |
| `web/src/results`, `web/src/charts` | Results table and charts, both drawn from a `ResultSet` |
| `web/src/screens` | The screens for signing in and setting up, given data and callbacks as props |
| `web/src/api` | API client, the types of its answers, errors and NDJSON streams |
| `web/src/routes.tsx`, `web/src/SignedInLayout.tsx`, `web/src/app` | The addresses of the web app, what is around its pages, and what they share |
| `web/src/session` | Setup, sign-in, the signed-in user and unsaved work |
| `web/src/connections`, `web/src/questions`, `web/src/dashboards` | The pages of each area, connected to the API |
| `web/src/versions` | Comparing and restoring earlier versions of questions and dashboards |
| `web/src/events` | The page with events, their forms, and loading them once for all charts of a page |
| `web/src/library` | The page with all folders, and the dialogs for moving and deleting |
| `web/src/sharing` | The dialog to share a dashboard, the list of public links, and what other sites show |
| `web/src/tokens` | Access tokens in the account and in the settings |
| `web/src/shared` | The page for visitors with a public link. `shared.html` starts it, without the rest of the app |
| `web/src/secondFactor` | Setting up an authenticator app, its codes and the recovery codes, for the sign-in and the account |
| `web/src/theme` | Light and dark, and the colour themes: what they are made of, all other colours, and their file |
| `web/src/groups` | The list of the groups of both kinds, and their pages |
| `web/src/users`, `web/src/account` | The administration of users, and what everyone changes about themselves |
| `web/src/builder` | The visual query builder: the definition, its words, and the panel that changes it |
| `web/src/deeper` | What a click on a part of a chart does: next steps, the rows behind it, and going to another page |
| `web/src/files` | What says that something comes from files |
| `web/src/importing` | The page for an import, with its report |
| `web/src/schedules` | When a question runs, in words and as a form, and how old its result is |
| `web/src/alerts` | The list of alerts, the form for one, and its history |
| `web/src/reports` | The list of reports, the form for one with its preview, and its history |
| `web/src/recipients` | The fields for whom alerts and reports tell |
| `web/src/settings` | What the server is configured with, and the messages that it sent |
| `web/src/activity` | What everybody does and did, for administrators |
| `web/src/runs` | Running a query and exporting it from the browser, and what an answer is about |
| `website` | Public website. Its documentation is this folder, `docs` |

Each product area gets its own package under `internal`, for example `internal/connections`. It may import `server`, `store` and the areas it builds on. They must not import it: `newModules` in `cmd/plotgres/modules.go` connects them. There, `add` registers what belongs to an area right after it is made: its routes, its job, its work in the background, and how long its old records are kept.

## Server configuration

[Configuration](configuration.md) describes every variable. When you add one to `internal/config`, add it there too: `make site-check` compares it with the chart, which has all of them.

Hold secrets in `config.Secret`, which prints as `[redacted]`.

A new setting also needs a value in the Helm chart, or `make test-unit` fails: add it to `templates/_env.tpl` (twice: where it is set, and in the list below it), `values.yaml`, `values.schema.json` and `ci/full-values.yaml` in `charts/plotgres`, and to [kubernetes.md](kubernetes.md).

## Add a route

A package returns its routes, `modules.go` registers them with the area, and they get to `server.New` in `Options.Routes`:

```go
server.Route{
	Method:  http.MethodGet,
	Path:    "/api/connections/{id}",
	Access:  server.SignedIn,
	Handler: http.HandlerFunc(h.get),
}
```

- `Access` is required: `Public`, `SignedIn`, `Editor`, `Administrator`, or `PublicLink` for visitors, where nobody looks at the session. The server refuses to start if a route has none, so the integration tests fail too. Without a session they answer 401, and with a role that is too low 403. If the request [names another user](api.md#routes) than the one of the session, every route answers 409.
- **While an administrator [looks as somebody else](adr/0052-see-as-somebody-else.md), a route is refused unless it has `WhileLooking`.** Set it only if people need the route for looking at the library, a dashboard or a question, and it changes nothing, gives no file and hides what is private: `server.User.ID` is nobody's then, so whatever compares an owner with it finds nothing private. Where the access of the person counts, use `server.User.AccessID`, and never to decide who owns something. `TestWhileLookingOnlyLookingWorks` has the list of these routes, and `TestLookingHidesWhatIsPrivate` tries all of them with what `quietRoutes` says about them. In the web app, `user.look` is there then, and the role is that of a viewer.
- With `Scopes`, a route is for [access tokens](#the-public-api) and nothing else. Without, it knows no tokens.
- A role is only the first check. Handlers still check the access level on the connection with `internal/access`, as described in the [domain model](domain-model.md#permissions).
- Add the route to the table in `cmd/plotgres/api_access_integration_test.go`, which tests it for every role and level and fails if one is missing, and to [the API](api.md).
- `server.CurrentUser(r.Context())` is the user who sent the request. It panics on a `Public` route, which has no user.
- Read something that is spread over tables with `store.InSnapshot`. Use `store.InTx` for changes. It works the same whatever isolation level the database defaults to.
- The answers to `GET` are compressed, and others only with `OnlyReads`. Never set it on a route that changes something, or whose answer has a secret beside what somebody typed. `TestCompressedRoutes` has a list of both. [ADR 31](adr/0031-many-questions-and-small-servers.md) says why.
- `GET` handlers must not change anything. Every other method is refused with 403 when it comes from another site, and with 415 unless its content type is `application/json`, even without a body. `FormFromAnySite` lifts both for one route. Only the answers of SAML have it: such a handler must change nothing. With `ErrorPage`, a refusal is a page in place of JSON.
- Never remove or extend the time limit for reading a request while its body is not complete, also not after an error: the server would wait for the rest without a limit. `net/http` ends the limit itself at the end of a body.
- A body can arrive half a minute after the session was checked. A change therefore calls `access.Recheck` first in its transaction, and goes on with the context that it returns. It refuses whoever lost the role that the route needs. `Recheck.AsAdministrator` is the whole transaction for a change of an administrator, and refuses tokens and visitors too. Changes to users have their own `asAdministrator` and `asOneself`. What changes nothing in the metadata, such as sending a test message, calls `Recheck.Again` once the body is there. `TestLateRequestsDoNothing` takes the access away while a request is on its way, for every route that is not a `GET`: describe a new one there, or say why it cannot be tried.
- What reads from a data server for somebody, and is not a query in the history, goes through `Recheck.Read`. It checks the access, and stops the reading when the access ends. Use the request that it gives, also to decide what the person may see.
- Read the body with `server.ReadJSON`, and answer errors with `server.WriteFailure`. Return a `server.APIError` for expected ones. For any other, it logs the cause and hides it from the client. Start other log entries with `server.RequestAttrs`.
- For a long list with the newest entries first, `paging.Newest` gives the condition, the order and the limit of its statement, and `paging.Cut` the `next_before` of the answer.
- Answer with `server.WriteJSON` and `server.WriteError`, so that all errors look the same: `{"error": {"code", "message", "request_id"}}`.
- During startup, routes under `/api` answer 503 until the migrations finish, so handlers can rely on the schema. Known paths called with another method answer 405.
- Request bodies are limited to 1 MiB and 30 seconds. Routes that need no session, which are `Public` and `PublicLink`, accept 16 KiB within 10 seconds, and with `GET` none at all. Such a handler has to check its limits before it reads the body: use `auth.Service.ReadPublic` in place of `server.ReadJSON`, or a limit of its own. `TestNothingIsReadBeforeTheLimits` tries every route. The server keeps at most 2,000 connections open. To accept another, it closes the one that has been idle longest. If all have a request in progress, new ones wait. A response can last as long as it needs, but each write must finish within 30 seconds. `server.FinishBy` adds a limit for all of it. Flush streams with `http.NewResponseController`.
- To send statements of Plotgres itself to a data server, borrow a session with `query.Manager.Borrow`, which counts within the limits of the connection. If they read rows for a person and not only the system catalogs, call `ApplySettings` in their transaction, so that row-level security knows who asks. SQL that a person wrote always goes through `Execute`. The only exception is `catalog.LoadReads`, which lets PostgreSQL parse it and never runs it.
- `internal/runs/shared.go` runs identical queries once: those of a person always, and those of several people if the connection does not tell the database who asks. Others join only a query that runs already, so nobody waits for the limits of someone else. What decides that two are identical is `flightKey`: add everything there that can change the rows or who may see them. `keysOf` decides who may share: whatever makes the rows depend on the person belongs there.
- A request that was cut off is logged as `request aborted`, without a status.
- PostgreSQL can use one plan of a prepared statement for all values of its parameters. That plan has no use for a partial index, and is slow for values that are rare. Write a constant, such as a status, into the SQL. `TestListsFindWhatIsRareWithAnIndex` checks the lists.
- What runs with every card must be planned once for a connection, and not each time. An array in a parameter prevents that, so write `store.Array` around it there. `TestCardIsPlannedOnce` finds what is planned again.
- A question or a dashboard can be private. `questions.Open` and `dashboards.open` know that. A built question can read others: `questions.Open` adds them to its definition, as the user may see them, and `questions.Compiler.Nest` does so for one that is not saved. `library.ReadersOf` knows the other direction: ask it when something that you add to a question matters for those that read it. Whatever reads their tables in another way asks `library.MaySee`, or `library.RequireQuestion` in the transaction that stores or sends something about one, and uses `library.Listed` for lists. In other SQL, `library.MaySeeSQL` is the same rule as `MaySee`, and `access.Shared` says what the whole team and visitors may see: never write out the folder, the owner and the archive again. `TestPrivateItemsAreHidden` has every route that people use who are no administrators: add new ones there, with a request about something hidden, with a list that stays the same, or with the reason why it says nothing. `TestEveryPartAgreesWhoSeesWhat` compares all places that decide who sees something, for every role, level, folder and state: add a new place there too.
- Record what administrators would want to know later with `audit.Record`, in the transaction of the change. A new action needs a kind in `internal/audit/audit.go` and words in `web/src/activity/audit.ts`. Never give it the value of something that can be a secret.
- To tell someone something, add a kind to `internal/delivery` and a composer that writes the message when it is sent, then call `Outbox.Add` in the transaction of the change and `Outbox.Wake` after it. Never store what the message says: if it is about more than the user, name that in `Request.SubjectID`, which the composer gets. `Outbox.Accepts` tells whether a `Destination`, an address, a channel of Slack or the name of a webhook, may be used now. Ask it before the transaction. When a message that is no email fails for good, `Request.UserID` is who gets an email about it. Another way to send is a `delivery.Channel`, given to `delivery.New` in `modules.go`. If it uses HTTP, take the client of `internal/outbound`. `Message.About` is for channels that programs read. [Webhooks](webhooks.md) promises its fields: add some, but never remove or rename one.
- A long message has `Sections`, such as figures and tables, and `Files`. Each channel decides how much of it fits. If its content has to be stored until then, delete it with `Outbox.WhenFinished`.
- A table that only grows needs a `retention.Rule`, among the `records` of its feature in `cmd/plotgres/modules.go`.
- Logs contain the route pattern, not the path, because paths can contain secrets such as share tokens. Do not log query strings, bodies, credentials, SQL or values. `TestSecretsStayOutOfLogsAndEvents` sends a marker through the main flows and looks for it: add new flows there.

## A rule in Go and in TypeScript

Some rules exist twice, because the server and the browser both need them, such as how a period is read or how a chart is drawn. Most have one JSON file with examples beside the TypeScript, such as `web/src/results/formulaCases.json`, and the tests of both sides read it. When you write such a rule a second time, make a file like this, and name the other side in the comments of both.

## Add a setting to a question or a dashboard

Earlier versions have to have it too. [ADR 39](adr/0039-versions.md) has the reasons.

1. Read it from the database into `questions.Question`, or into the card, filter or `content` of the package `dashboards`. `contentOf` in `versions.go` of each package makes the document of a version. If the setting is a new field of the question itself, add it there.
2. For a dashboard, `restoring.input` in `internal/dashboards/versions.go` says what comes back, and `restoring.card` does for a card. A filter and a tab come back as a whole.
3. If it refers to something that can be deleted, forget that in `readContents` or `forgetDeleted`, as the foreign key does. Never store the name of what it refers to: add it in `nameLinks` or `show`, for whoever may see it now. If saving refuses it, leave it out in `input.leaveOut` or `restoring`, and say so. If somebody can restore it who may not see it, treat it as the list of a filter.
4. Use it in `everySetting` in `cmd/plotgres/api_versions_integration_test.go`, with a value that is not the default, and twice if it has an order. If a request that leaves it out keeps what is there, empty it in `emptied`. `TestEveryColumnIsInTheVersions` fails until it is in the versions, and `TestEverythingComesBack` until it can be restored. What is no part of a version goes into `notInVersions`, with the reason.
5. Give it words in `web/src/versions/question.ts` or `dashboard.ts`. The types ask for them.

If something else refers to a card, a filter or a tab, and goes or stops with it, compare it in `internal/dashboards/effects.go`. People read that before they restore a version.

Whatever changes the row of a question or a dashboard and its `version` in another place first calls `Keeper.Keep`, or `dashboards.KeepVersion`, and sets `restored_from` to null.

## Add a kind of job

`internal/jobs` runs work on schedules. [ADR 11](adr/0011-scheduled-jobs.md) has the rules. `internal/results/job.go`, `internal/alerts/job.go` and `internal/reports/job.go` are examples. To add one:

1. Create a table for what the schedules are about, with `schedule_id uuid PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE`.
2. Implement `jobs.Kind`, and name it as the `job` of its feature in `cmd/plotgres/modules.go`.
3. Call `jobs.Create`, `jobs.Change` and `jobs.Delete` in the transaction that changes your table. They validate the schedule. Who may do it is up to you.

- `Run` acts as `run.Owner`. Check with `internal/access` what that user may do now, as for a request. Do it in every run: it may have changed since the last one.
- Send queries with `Background: true`, and borrow sessions with a context of `query.InBackground`, so that people go first.
- A job has no session. `server.WithOwner` makes the owner the current user, and `access.Recheck` then checks their role and access without one.
- Store results with `run.Save`. It refuses if another instance has the run by now, or if the owner changed. Keep its transaction short, because the run cannot be renewed meanwhile. A run can be repeated, so replace what an earlier one stored.
- If you record failures, store with `run.SaveLast` in place of `run.Save`, so that only the last attempt counts. A repeated run has the same `run.ID`.
- If your kind has a history of its own, implement `jobs.Recorder`, which hears of failures, and of times that were missed.
- If there can be very many of a kind, call `KeepToHalf`, so that they leave half of the workers to the others. For one that takes long, call `KeepToOne`. Its owners then take turns.
- What a job is about can go to the archive. Call `jobs.Suspend` and `jobs.Restore` then, from `kept` in `modules.go`, and check with `internal/library` whether the owner may still see it, in each run and again before anything leaves Plotgres.
- Return soon after the context ends. Set a time limit for everything that waits.
- Return a `jobs.Failure` for what people should know, with `Final` if another attempt is useless. Its message is stored and shown, so it must not quote an error of PostgreSQL, which can contain SQL and values. Any error is also logged, so do not wrap such texts either.
- Test it with several instances as in `internal/jobs/jobs_integration_test.go`. Tests let time go by with an `UPDATE` of `due_at` and `next_run_at`.

**Where nothing runs by itself**, a [route](configuration.md#due-work) does what is due. [ADR 65](adr/0065-due-work-by-a-route.md) explains it. New regular work of a feature needs both `background`, a loop, and `now`, the same once, in `cmd/plotgres/modules.go`. What an instance does only for itself, such as reading the keys of a provider again, belongs in `own`. If something goes on after an answer because a person asked for it, count it with `Outbox.Afterwards`, or a host stops the process before it is done.

## Add a kind of visualization

A kind, such as `bar` or `pivot`, is described once on the server and once in the web app. [ADR 38](adr/0038-kinds-of-charts.md) says why.

1. Add a row to `chartKinds` in `internal/questions/kinds.go`. Access of visitors, reports, sizes of cards, time series, checks, the public API and the tools of MCP follow it.
2. Add a row to `kinds` in `web/src/charts/kinds.ts`. Names, icons, lists, settings and the rules for series follow it.
3. Add the same facts to `web/src/charts/kinds.json`, an example to `drawnCases.json`, and with `Picture` also some to `pictureCases.json`. The tests of both sides read these files. `TestKindsAreThoseOfTheWebApp` names each file that lacks a kind.
4. Add a migration that lets the constraints of `visualizations` take it. `kinds_integration_test.go` fails until then.
5. Say which rows of the result each part stands for, as `partAt` and `part` do in `web/src/charts/model.ts`, and hand it to the `PartContext` when somebody presses it, also with the keyboard. See [going deeper](#going-deeper-with-a-click).
6. Write what only this kind has: an entry in `prepare` in `web/src/charts/model.ts`, which the compiler asks for, and how it is drawn, in `options.ts` for a canvas or as a component beside `Pivot.tsx`.

The kinds with `Picture` in `kinds.go` are also drawn for [emails](adr/0058-pictures-in-emails.md), in `internal/pictures`. `chart.go` and `kinds.go` in `internal/reports` decide what they show. The server finds countries by `web/src/charts/countryNames.json`: run `node scripts/country-names.ts` after a change of `countries.json` or `countries.ts`. If you change which series, order, colours or sums they show, change both, and add an example to `web/src/charts/pictureCases.json`, which the tests of both read. `PICTURES_DIR=/tmp/pictures go test ./internal/pictures ./internal/reports` saves pictures and an email, to look at them. A new kind has no picture until it has `Picture`, and a function in `picture` of `internal/reports/picture.go` that draws it.

`go test ./internal/publicapi -update` writes the new OpenAPI description. If a kind needs a property that no other one has, add it to both descriptions and do not ask for its name elsewhere.

## Going deeper with a click

[ADR 46](adr/0046-going-deeper-with-a-click.md) has the reasons.

- A `ChartPart` in `web/src/charts/part.ts` names rows of the result, and never a label. `partValues.ts` makes of it the groups of a definition or the values of filters. If the rows do not say exactly which groups are meant, it returns a sentence, and never the nearest guess.
- `PartContext` has what a press does. Where nobody provides it, a chart does nothing. So a new place that shows charts has to decide it.
- `internal/builder/behind.go` finds the rows with the same expression that makes the groups. If a column can form groups in a new way, add it there. `checkEveryPart` in `behind_integration_test.go` compares the rows behind every group with a list of all rows, for every type: add a new type to its table.
- `compare.go` splits a change between two periods. What adds up is decided by `addsUp`. `compareAll` in `compare_integration_test.go` calculates each answer again from the rows behind both periods: use it for every new case. In the web app, `deeper/changes.ts` reads the answer. [ADR 50](adr/0050-what-changed-between-two-periods.md) has the reasons.
- A question about how values spread is `internal/builder/box.go`. `TestRandomBoxes` compares its SQL with boxes that Go works out. Its columns are the groups, so `behind.go` and `steps.go` need to know nothing else of it.
- Cohorts have no parts: `prepareCohorts` in `web/src/charts/cohorts.ts` gives none, and the server refuses `behind` and `compare` for them. [ADR 51](adr/0051-cohorts.md) says why.
- `steps.go` has only ordinary filters. `needOf` returns false where none says exactly the same as the group.
- `internal/dashboards/clicks.go` decides who may choose a target, who hears of it, and what visitors get. If a click learns something new, visitors do not get it until `clickForVisitor` says so. `TestClicksOfVisitors` and `TestClicksInOtherSites` have the attempts to get more.

## Stored results

`internal/results` stores the results of questions with a schedule. [ADR 14](adr/0014-stored-results.md) has the reasons.

- A result is about a `Source`: one version of what the question asks, on one version of its connection. Read it in the snapshot from which you read the question, with `SourceOf`. If you add something that changes what a question returns, increase one of the two versions with it, in `sameQuery` or in `source` of a connection.
- A `Recorder` is a `query.Consumer`, so it can stand beside another one. What it stores is visible only after `Complete`.
- `Stored.Read` gives a result to a `query.Consumer`, as if it had just been queried. The caller has checked the access before.
- `Runner` runs a question for a job, with any `query.Consumer`. The checks of [alerts](adr/0016-alerts.md) use it too, and store no result. [Reports](adr/0021-scheduled-reports.md) use `RunCard`, which does the same for a card with its filters.

## Pasted lists

[ADR 49](adr/0049-pasted-lists.md) has the reasons.

- `parameters.Template.WithLists` gives SQL its lists, and `parameters.ReadLists` does so for SQL that Plotgres made. Nothing else puts them in. Whatever parses SQL to run it needs them, or `Bind` refuses it.
- `lists.Find` decides which lists somebody may use in SQL that is not saved, and `lists.QueueOfQuestions` for saved questions. `questions.Open` adds them.
- No answer may depend on whether a private list or a private question has a name. `TestNamesOfListsTellNothing` compares a name in use with one that nobody uses. Add each new address that takes the name of a list.
- Whatever gives the team a question calls `library.CheckReaders`, which also looks for lists that the team never had.
- Call `questions.Service.ListChanged` in the transaction of whatever changes a list.
- `internal/lists/reading_test.go` has a line for each way to write a number or a day. Add one before you change how something is read.

<a id="help-with-sql"></a>

## AI SQL assistant

[ADR 54](adr/0054-help-with-sql.md) has the reasons.

- **Only `compose` in `internal/sqlhelp/prompt.go` writes what is sent.** It gets an `input`, which has no field for data, and a catalog. If a catalog learns something new, `describeTable` leaves it out until you add it. `TestOnlyNamesTypesKeysAndComments` and `TestOnlyTheSchemaIsSent` compare all of it.
- A preview and a request come from the same function, `prepare`. Keep it so: people read the one and agree to the other.
- An answer is text. Never show it as HTML or Markdown, and never run it.
- `e2e/model/server.ts` is the model of the end-to-end tests, and `testslack` with another host that of the integration tests. **No test may ask a real one.**
- To try it with `make dev`, start that program with `node e2e/model/server.ts`, and pass `PLOTGRES_SQL_HELP_PROVIDER=chat_completions`, `PLOTGRES_SQL_HELP_URL=http://host.docker.internal:8000/v1` and `PLOTGRES_SQL_HELP_MODEL=made-up`. If Go is installed on your computer, write `localhost`.

## Maps

[ADR 30](adr/0030-maps.md) has the reasons.

- `query.Request.ConvertPlaces` puts a statement around the one of the person, which makes GeoJSON of the values of PostGIS: see `internal/query/places.go`. Everything but an export and the public API asks for it. A new way to run a query should too, unless it is for a file or a program: `exact` in `internal/runs`.
- If the statement around needs another function of PostGIS, call it with all arguments and exactly their types, and add it to `placeFunctions`. `TestConvertingPlacesRunsNothingOfOthers` then tries it with functions of somebody else.
- A value that could not be converted stays as PostGIS writes it. The web app reads from its first bytes whether the reference system is missing.
- `prepareMap` in `web/src/charts/mapModel.ts` decides what is drawn, and needs no browser. `MapCanvas.tsx` draws it with Leaflet, and is loaded only then.
- Never give Leaflet a string from a result: it takes it for HTML. Give it an element with `textContent`.
- `scripts/map-outlines.ts` makes the coastlines and borders from two files of Natural Earth. `scripts/map-countries.ts` makes the shapes of the countries from another one, and says where to get it.
- A map of regions is a map whose places are countries: `prepareRegions` in `web/src/charts/regionModel.ts` makes the same `MapChart`, with what is below it. `web/src/charts/countries.ts` finds a country by a text. Add a name that people use to `otherNames` there. All of this is loaded only for such a map, so `prepareChart` gets it as an argument, and says `loading` without it.
- The tests with PostGIS begin with `testdb.NeedPostGIS(t)`, which skips them where PostgreSQL does not have it, as in `make db-up`. CI has it, and sets `PLOTGRES_TEST_NEEDS_POSTGIS`, with which they fail instead. To run them, start a server from [compose.test.yaml](../compose.test.yaml), such as `docker compose --file compose.test.yaml up --detach --wait tested-19`, and set `PLOTGRES_TEST_DATABASE_URL` to it. Its port is 25432. The image exists only for amd64, so it is slow on other machines.

## Paper and pictures

[ADR 35](adr/0035-dashboards-as-a-file.md) has the reasons.

- `print/usePrinting.tsx` prints a sheet that is drawn beside the page, so nothing on the screen changes. It gets a function that makes the sheet from the answers that the page has. Never load anything for it.
- `PaperContext` in `charts/paper.ts` tells what is inside that it is on paper or in a picture. Nobody can press, point or scroll there: leave out buttons, say in words what a tooltip says, and never let anything scroll. Draw at once, in a `useLayoutEffect`: if the menu of the browser prints, it waits for nothing. What cannot be there at once has `waitingMark` until it is.
- What somebody chose on the screen, such as a series that is switched off, goes into the `ShownMemory` of the card, and paper reads it there.
- `print/layout.ts` decides which cards stay beside each other. A new kind of chart says in `measure` of `print/Sheet.tsx` how much room it needs.
- Units of containers, such as `cqi`, do not work on paper in Firefox. `usePaperWidth` has the width. WebKit takes `vw` from the window and not from the paper. So no size of letters follows the paper: what is too wide for a narrow one breaks into lines.
- Paper does not depend on the device. `print/sizes.module.css` has the sizes of the tokens in pixels. A rule in `rem` that paper uses needs one in pixels under `[data-paper]`, and queries of containers do not count there.
- `print/toCanvas.ts` draws the elements of a chart on a canvas for a picture. It knows grounds, borders, texts, canvases and the shapes of maps. If a chart uses something else, such as a gradient, add it there.
- `savedPdf` in `e2e/printing.ts` returns the texts of each page of the PDF that Chromium makes. `print.spec.ts` has a card of every kind: add new ones. Look at the pages yourself too: a text can be there and be covered.

## Public links

[ADR 18](adr/0018-public-links.md) has the reasons. A visitor is `server.WithVisitor`: the person who made the link, with `User.Link` in the place of a session.

- They have the role `viewer`. `internal/access` looks up the role of the person who made the link, because the levels depend on it.
- What is done for a visitor has a context of `store.ForVisitor`, which keeps it to half of the connections of the metadata database. Requests with a link have it already.
- A result for visitors is complete in memory before it is sent, see `runs/answers.go`. That counts what all of them take. `forVisitor` cuts it for each delivery: `questions.Visualization.Drawn` says which columns a chart draws, from [the description of its kind](#add-a-kind-of-visualization). Change it together with `prepareChart` in `web/src/charts/model.ts`.
- `internal/access` decides what that means. If you check access in the usual ways, with `access.Recheck`, `Recheck.Read` or the levels, it holds for visitors too.
- Everything that a visitor gets is a field of `dashboards.VisitorView` or a line of `runs/visitor.go`. Before you add one, think of a stranger who reads it. `TestPublicAnswersContainNothingElse` lists all of them.
- Events are chosen one by one for each link, see [ADR 48](adr/0048-events-on-charts.md). Never replace that by a rule that later events can fit.
- A link never tells whether a value is in a list that it does not show. `internal/dashboards/fixed.go` refuses such values before anything is looked up, and an embed does not ask the list, see [ADR 43](adr/0043-lists-that-a-link-does-not-show.md).
- A new error reaches visitors as `card_failed`, unless you add it to `toVisitor`.
- If a dashboard, a card or a connection gets a new rule for who may see it, visitors have to follow it. `api_sharing_integration_test.go` has a test for each way in which a link ends.
- [Which tables are public](adr/0028-public-tables.md) goes down from the link to the table. If a link can show something new, add it to `linkedOn` and `cardsShown` in `internal/sharing/tables.go`. If a question can read data in a new way, add it to `questions.Source`. `internal/catalog/reads.go` asks PostgreSQL about the rest. Whatever it cannot know has to be a `Doubt`, and never an answer without that table.
- **An embed is a link with `Signed`.** [ADR 40](adr/0040-signed-embedding.md) has the reasons. What asks only whether `User.Link` is there holds for both. What differs is in `internal/sharing/embed_*.go` and `internal/dashboards/embed.go`.
- A signed value decides whose rows somebody sees. Whatever gives values to a question goes through `CardQuery.SignedParameters`, and `given.needed` in `internal/runs` names the parameters that must not get lost. If SQL gets another way to leave a part out, `parameters.Template.Drops` has to know it. What is kept for visitors uses `User.Principal`, which has the signed values. `api_embedding_integration_test.go` has a test for each attack: add new ones there.
- What `web/src/shared` imports gets into the page for visitors. The build fails if that is the router, the session, the shell or the editor.

## Import from other products

[ADR 41](adr/0041-import-from-other-products.md) has the reasons.

- `metabase*.go` and `redash*.go` in `internal/importing` read a product and make a `found`, which knows neither. `plan.go` compares it with what is here, and `write.go` carries out the plan. Only `source.go` opens a connection.
- **When Plotgres learns something**, such as another chart or tabs, change the function that converts it, and remove its note. What was imported before is updated with the next import, because its hash is another one.
- Say with `approximate` what is different, and with `skip` what would give other numbers without an error.
- What a plan has must be the same each time that it is made, or the import refuses. So never let the order of a map decide something.
- `testdata` has answers of real installations, with only the fields that Plotgres reads. The tests replay them, also in `cmd/plotgres/api_import_integration_test.go` and, in the browser, in `e2e/tests/import.spec.ts`. If a reader asks for something new, record them again:

```sh
make import-examples
```

This starts a sample database and first Metabase, then Redash, fills them through their APIs, reads them, runs every question that was converted, and writes `testdata`. It needs 3 GB of memory and a few minutes, and is not a part of CI. `IMPORT_PRODUCTS=redash` takes only one of them. `IMPORT_METABASE` and `IMPORT_REDASH` choose the versions, for example `make import-examples IMPORT_METABASE=v0.58-lts IMPORT_REDASH=10.1.0.b50633`. Add a new version to `isTested`, the tests and [the guide](import.md).

## Files

[ADR 55](adr/0055-content-in-files.md) has the reasons.

- `model.go` in `internal/files` has a type for each kind of file, and `yaml.go` writes and reads all of them by their fields. **A new setting of a question or a dashboard needs nothing here**, if it is in the types that the API has: `TestEveryFieldSurvives` tries every field. If its usual value is not the zero value, add it to `usual`. If it names something by an identifier, both `export.go` and `apply_library.go` have to translate that. Add it to `everything` in `cmd/plotgres/api_files_integration_test.go`, which exports, applies to an empty installation and exports again.
- A dry run is the run itself, taken back at the end. What a report says must be the same each time, so never let the order of a map decide something, and do not name an identifier that was just made.
- What a person can correct is a `wrong` or a `server.APIError`, which `applying.try` puts into the report. Every other error ends the run.
- What the person may not know of is `absent`, exactly like something that does not exist.
- The example in the guide is applied by `TestTheGuideForFiles`.
- If a field gets another meaning, raise `Format` and convert older files in `parseAll`.

## The public API

[ADR 23](adr/0023-public-api.md) has the reasons.

- **`internal/publicapi` is a promise.** Add addresses and fields, but never remove or rename one. To add an address, add it to `endpoints` and to the table in `cmd/plotgres/api_tokens_integration_test.go`, and write the description again with `go test ./internal/publicapi -update`.
- A request with a token has a `server.User` with `Token` in the place of a session. `internal/access` knows what that means. If you check access in the usual ways, it holds for tokens too.
- With a service token, `User.ID` is that of the token, and is in no table of users. Use `User.PersonID()` for a column that refers to a person: it is nil then. `audit.CurrentUser` does so too.
- No token has the role of an administrator, so a check for that role always refuses them. `access.RequireAdministratorFor` is the only exception, for [files](#files).
- What ends all sessions of a person has to end their tokens. `revokeSessions` does both.
- `internal/access/tokens.go` is the only place that decides whether a token works: `TokenState`. Whatever else has to end or pause a token belongs there. Requests, changes and what runs all ask it.
- With `InspectsToken`, a route has limits of its own, so that it also answers a token that is at those for its other requests.
- **What programs build** is in `internal/publicapi/building.go`: the types and one method for each operation. The addresses and the tools of the MCP server both use them, so neither has rules of its own. The rules are in `questions`, `dashboards`, `library`, `results` and `alerts`, in the file `api.go` where there is one.
- What a token must not change is in `library.KeepInside`: whatever leaves Plotgres by itself. If there is another way in which something leaves it, such as a new kind of message, add it there. `TestATokenPublishesNothing` tries each way. `keepForOthers` beside it has what others lose when something becomes private: add new ways to use a question there.
- Whoever can save a question that asks something new, and run it, can read everything. So all that does this needs `sql:run`: call `server.RequireScope`.
- The tag `input` is for the schema of a tool: `optional` for what only answers always have, and `-` for what a program cannot send.
- A tool of the MCP server needs its scopes, what it `does` and the sentence `asData` in its description. It returns an `answer` made of parts, with `long` or `list` for whatever can be long. `answer.encode` marks it as data and keeps the limit in bytes, for every tool. `encodeError` does so for errors.
- The end-to-end tests also run the site in `docs/embedding.md` as it stands there, in `e2e/tests/sharing.spec.ts`.
- The end-to-end tests run every example of `docs/public-api.md` with `curl` and `python3`, in `e2e/tests/tokens.spec.ts`. They replace the address, the token and the identifier of the question that stand there.
- **Applications that sign in** are in `internal/oauth`, which has the rules of the protocol and no database, and `internal/tokens/applications.go`. [ADR 34](adr/0034-sign-in-for-applications.md) has the reasons. Their tokens work only on routes with `ForApplications`. A route with `Form` takes a form from a program. To try it with `make dev`, set `PLOTGRES_PUBLIC_URL=http://localhost:5173`: then an application can be on your computer too, with an address such as `http://localhost:9000/client.json`. `e2e/application.ts` is a small one.
- `TestTokensWorkNowhereElse` sends a token to every other route. The rest of what must not be possible is in the tests that begin with `Attack`.

## Users and sessions

[ADR 7](adr/0007-authentication.md) has the reasons. What it leaves open is set in `internal/auth`:

- A session ends after 7 days without use, and 30 days after signing in or changing the password. `access.ValidSession` is the only condition for that: use it wherever a session is read. Changing a role applies to the next request, and ends what the person may not run any more.
- A link to choose a password works for 24 hours, and one that somebody asked for at the sign-in for 1 hour.
- One address can ask for a forgotten password 10 times, and then has to wait between requests, from half a minute to 10 minutes. One user gets at most 3 of these links in an hour, which all work until one is used. If they do not arrive, requests cause at most 10 attempts in an hour. At most 100 requests wait to be looked at; more get 503, whoever they are about.
- At most 2 passwords are hashed at once, in each instance. Others wait up to 20 seconds, then get 503.
- After 20 failed attempts from one address (one /64 network for IPv6), further ones are refused with 429 for a time that doubles from 1 second to 1 minute. One address can have 100 attempts in progress, or one after too many failures. In total, 1,000 can be in progress; more get 503. Many fresh addresses together can still fill that limit, so nobody can sign in until their attempts end. People who are signed in are not affected. After 5 failures on one account, from anywhere, attempts on it are not refused but wait first, from half a second to 8 seconds. Failures are forgotten after 15 minutes without an attempt. Each instance counts separately, in memory. An attacker with very many addresses can still guess in parallel and keep the hashing busy, because stopping that would also lock people out.
- Behind a reverse proxy, set `PLOTGRES_TRUSTED_PROXIES`. Otherwise everyone shares the proxy's address, and one attacker can block sign-in for all.
- Events such as failed sign-ins are in the server log. They identify users by id, and never contain the email that was tried.

To call the API with curl, sign in and send the cookie back. curl sends no `Origin`, so it is not taken for another site:

```sh
curl -c cookies -H 'Content-Type: application/json' -d '{"email": "...", "password": "..."}' localhost:8080/api/session
curl -b cookies localhost:8080/api/account
```

### Sign-in providers

[ADR 13](adr/0013-sign-in-providers.md) has the reasons.

- `internal/openid` finds out who someone is, and hands an `auth.Person` to `internal/auth`, which decides which account they get. Another protocol does the same from a package of its own.
- `Email` of a person is empty unless the provider verified it, and `MayConnect` is set only if the operator listed its domain. Keep it so: together they connect people to accounts.
- Names of providers are only shown. Look for a provider by its ID or its issuer.
- The tests use two providers. A real one, [Dex](https://dexidp.io), runs in a container, configured by `e2e/openid/dex.yaml`, for the integration and end-to-end tests. For what no real one does, such as wrong tokens and the claims of Google and Microsoft, `internal/openid` has a server that signs whatever a test wants.

[ADR 24](adr/0024-groups-of-providers.md) has the reasons for groups.

- `auth.Person.Groups` is nil if groups are not read. If they are not known, set `Problem`, and never give a part of them. No names at all means that the person is in no group.
- `internal/auth/groups.go` stores who is in which group, and `roles.go` decides the role. Whatever ends a group or an identity calls `settleRoles` in the same transaction, after `lockAdministrators`. `users.role` is always the role that applies, so nothing else has to know about groups. If the provider did not say that the person left, end groups with `endUnconfirmed`, which holds a lower role. Every new way to sign in has to call `applyGroups` with `signsIn`, because each sign-in ends what it does not confirm.
- `access.HasGroups` and `access.GroupsUntil` say who has something from groups, and until when. Sessions and the pause of tokens use them.
- `internal/access` adds what groups give to each level. `access.GroupAccess` is the only place that knows who has something from a group, of a provider or [made in Plotgres](adr/0033-groups-of-people.md). Nothing else may read `connection_grants` or the tables of the groups to decide something. A test about access from groups should try both kinds: see `bothKinds` in `cmd/plotgres/api_groups_integration_test.go`.
- Dex sends groups for `greta@example.org`, with the scope `groups`. For Microsoft Graph and for wrong claims, the server in `internal/openid` answers what a test wants.

[ADR 20](adr/0020-saml.md) has the reasons for SAML.

- `inspect` in `internal/saml/document.go` refuses what no plain answer has, before the library sees it. If a real provider needs more, allow exactly that, and add the document to the tests.
- `internal/saml/attacks_test.go` has one test for each known attack. They need no database. An update of `crewjam/saml` must pass them, and its advisories are worth reading.
- `internal/saml/idp_test.go` signs whatever a test wants. A real provider, [Mock SAML](https://github.com/ory/mocksaml), runs in a container for the integration and end-to-end tests. It has other code for signatures, lets anyone in as anyone, and gets a new key at each start.
- To try it with `make dev`, run `make saml-up` and set `PLOTGRES_SAML_METADATA_URL=http://saml.localhost:5557/api/saml/metadata`, `PLOTGRES_SAML_ID_ATTRIBUTE=id`, `PLOTGRES_SAML_ALLOWED_DOMAINS=example.org` and `PLOTGRES_SAML_DEFAULT_ROLE=viewer`.

To try OpenID Connect with `make dev`, start Dex and pass the settings. Sign in as `nele@example.org` with `made-up password`:

```sh
make oidc-up
PLOTGRES_OIDC_ISSUER=http://oidc.localhost:5556/dex PLOTGRES_OIDC_CLIENT_ID=plotgres \
  PLOTGRES_OIDC_CLIENT_SECRET=made-up-client-secret PLOTGRES_OIDC_ALLOWED_DOMAINS=example.org \
  PLOTGRES_OIDC_DEFAULT_ROLE=viewer make dev
```

If Go is installed on your computer, write `localhost` in place of `oidc.localhost`.

## Add a migration

Add the next numbered file to `internal/store/migrations`, for example `0003_create_connections.sql`.

- Each file runs in its own transaction, so it must not contain `BEGIN`, `COMMIT` or statements that cannot run in a transaction, such as `CREATE INDEX CONCURRENTLY`.
- A migration has no time limit, except that it fails after waiting 60 seconds for a table lock.
- Name the schema explicitly: `plotgres.users`. See [the name of the schema](#the-name-of-the-schema).
- Never edit or renumber a migration that has been released. Its checksum is recorded, and the server refuses to start if it changed. Add a new one instead.
- There are no down migrations. While developing, `make clean` gives you an empty database.

## The name of the schema

People can [choose the name](configuration.md#the-schema) of the schema of Plotgres, but our SQL never sees it. Write `plotgres.` before every table, in queries and migrations. If the name is another one, `internal/store/schema` puts it there on the way to the server. [ADR 19](adr/0019-name-of-the-schema.md) has the reasons.

- It replaces `plotgres.`, `"plotgres".` and `SCHEMA plotgres`, written exactly so. The rest of a statement stays as it is, and so do strings, comments and values.
- In a string, it replaces `plotgres` only at the start of an argument written directly in `to_regclass('plotgres…')`, `to_regnamespace('plotgres…')` or `hashtextextended('plotgres …')`. Do not write `'plotgres.users'::regclass`.
- **Take advisory locks with a text that starts with `plotgres `**: `pg_advisory_xact_lock(hashtextextended('plotgres schedules of ' || $1, 0))`. So two installations in one database do not wait for each other. A number written in the SQL also works, but only as the single argument: `pg_advisory_xact_lock(7203684113)`. A key that is a parameter, or made of two numbers, would be the same for both. Never change the key of a lock that a release has, because two versions run at the same time during an update.
- Do not write strings with backslashes, `E'it\'s'`: it would take the wrong part for a string.
- It works only on connections of `store.Open`. A test that connects itself uses `testdb.Connect`. Give `testdb.Schema()` to both: the tests can then run with another name, as CI does for the packages that open a store:

  ```sh
  make test-integration PLOTGRES_TEST_DATABASE_SCHEMA='My "BI" data'
  ```

- Data servers are different: there, `schema.Installations` finds every Plotgres by its tables `schema_migrations` and `instance_settings`. If a migration changes the columns that it looks for, versions before and after it must still recognise each other.

## The public address

`address.Public` is where people open Plotgres. It can have a path, and most code should not know: `internal/server/path.go` takes it off each request, so routes have none. What leaves the server needs it.

- **`To("/questions/1")`** is for a link, and for everything else that people or programs open.
- **`Origin()`** is for what browsers compare: the header `Origin`, or the content security policy. It has another type than a text, and never a path.
- **`Cookie` and `CookieName`** make every cookie. Never write one by hand.
- In the web app, `src/address.ts` has the same: `onServer` for a request, `fromElsewhere` for what people copy, and `storageName` for a name in the storage of the browser. Links of the router need nothing. Never write `fetch("/api/…")` or `window.location.origin`.
- The build does not know the path. Scripts and styles find each other from where they are, and the server puts the path into the pages when it starts. [ADR 63](adr/0063-below-a-path.md) has the reasons.

The integration tests that have a public address can all run below a path, as CI does together with another name of the schema:

```sh
make test-integration PLOTGRES_TEST_PATH=/team/analytics
```

## Tests

Files that need PostgreSQL start with `//go:build integration`. Call `testdb.New(t)` to get the URL of an empty database that is dropped when the test ends. Such tests can use `t.Parallel()`. Tests of the API as a whole are in `cmd/plotgres/api_*_integration_test.go`: `newAPI(t)` starts everything behind a real HTTP server, with one database for the metadata and one to query.

Most of the time of these tests is waiting, so what they wait for counts:

- `storetest.New(t)` returns a metadata database that has every migration already. The migrations run once in each package, and each test gets a copy. The package needs `func TestMain(m *testing.M) { storetest.Main(m) }`. Use `testdb.New(t)` for the databases that people query, and where the migrations are what is tested.
- `make pooler-up` starts PgBouncer in transaction mode, and `PLOTGRES_TEST_POOLER` is its host and port. `make test-integration` does both. Tests of what depends on a transaction or a session use `everyWay` in `internal/query`, which runs them directly and through the pooler.
- The SQL that `internal/query/rights.go` writes is for the databases of others. `TestTheSQLTakesTheRightAway` runs it and looks again: add each new right there. Names in it come from the database, so they are always quoted, and never in a comment.
- The SQL of `internal/query/identity.go` runs in the databases of others and has to hold against any SQL. Add each new idea to get around it to `TestSignedIdentityCannotBeChanged`.
- `testdb.NewForeign(t)` returns a database on another server, for tests of foreign tables. Where CI [runs all versions](#versions-of-postgresql), it gives a PostgreSQL 14 to the tests with 19, one with 15 to those with 18, and so on. In a pull request with 19 alone, both servers are 19. They are set with `PLOTGRES_TEST_FOREIGN_DATABASE_URL`, and with `PLOTGRES_TEST_FOREIGN_ADDRESS` for the host and port that the first server has to use. Without them, it is the same server, which then connects to itself.
- Wait for a signal, such as a line in the log or a row, with `await`, and never for a time. A time is right only to show that something does *not* happen.
- PostgreSQL sends rows when it has 8 kB of them. A slow query with short rows seems to hang until then: add `repeat('x', 9000)`.
- Failed sign-ins to one account wait longer each time, up to 8 seconds. Use a new e-mail address for each.
- Each session of a role starts with the settings of the role. Take back a short `statement_timeout` before the test goes on to something else.
- A test that measures memory must not use `t.Parallel()`. Everything else should.

Tests of the web app wait for what they expect, with `findBy…` or `waitFor`, and never for a time: the limits in `vite.config.ts` and `test/setup.ts` only stop what hangs. Effects can run after what they belong to has appeared. That something is fast enough is measured with `test/growth.ts`, which counts only the processor time of the test.

## End-to-end tests

New screens and endpoints come with end-to-end tests. They run the production image with a real PostgreSQL, in Chrome, and nothing in Plotgres is mocked. CI runs them on every pull request. `make check` does not, so run `make e2e` too before pushing.

| Command | What it does |
|---|---|
| `make e2e-up` | Builds and starts everything from nothing, then prints the address, one account per role and the logins of the sample database. Ctrl-C removes everything |
| `make e2e-up DEV=1` | The same, with the web app from Vite, so that changes to it appear at once. Restart after changing Go code. Other values of `DEV` do nothing |
| `make e2e` | Starts a new environment, runs the tests in it and removes it. The first test completes the setup in the browser |
| `make e2e-ui` | The same, in the interactive test runner. It also takes `DEV=1` |
| `make e2e-test` | Runs the tests against a running `make e2e-up`. Give both the same variables |
| `make e2e-down` | Removes the containers of an environment that was killed before it could clean up. A Vite server started with `DEV=1` must be stopped by hand |

`ARGS` goes to Playwright: `make e2e ARGS='tests/session.spec.ts --headed'`. The tests use the installed Google Chrome, and Playwright's own Chromium when `CI` is set.

To run several environments at the same time, give each its own `DOCKER_PREFIX` and ports: `E2E_PORT` (8090), `E2E_DB_PORT` (25439), `E2E_OIDC_PORT` (5566), `E2E_SAML_PORT` (5567) and, with `DEV=1`, `E2E_WEB_PORT` (5183). `E2E_IMAGE` runs an existing image instead of building one.

`make e2e E2E_PATH=/analytics` runs the same tests with Plotgres [below that path](reverse-proxy.md#below-a-path). They write addresses without it, such as `page.goto("/questions")`, and `e2e/path.ts` puts it before them. A script that a test runs in the page has to use `url` or `path` of `environment.ts` itself. **Every test then fails if a page asks for something outside of the path.** CI runs a few files like that. It does not work with `DEV=1`.

### Results

`e2e/test-results/<DOCKER_PREFIX>` has the results of the last run. For each failed test, `failures` has a trace, a screenshot and the server log from that time. `report` is the same as a web page. In CI, the artifacts `browser-tests-…` have them if a test failed, even if it passed when repeated. A test that passes only when repeated is reported as flaky: find the cause.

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
- Select by role, label or text, and wait with `expect(...)`. Lint refuses CSS selectors and fixed waits.
- Console errors, uncaught exceptions and violations of the content security policy fail the test. If one is part of the test, use `browserErrors.expect(/status of 401/)`.
- `screenshot(page, name)` saves a light and a dark version in `e2e/test-results/<DOCKER_PREFIX>/screenshots`, which can be given to `scripts/publish-screenshots.sh`.
- `mailTo` in `mail.ts` waits for an email and returns it. Everything that Plotgres sends goes to [Mailpit](https://mailpit.axllent.org), a real SMTP server that asks for TLS and a password. Only `example.com` may get email.
- `expectAccessible(page, ready)` in `accessibility.ts` looks at a screen with [axe](https://github.com/dequelabs/axe-core), on a desktop and on a phone, in light and dark. `tests/accessibility.spec.ts` does it for the main screens: add new ones there. Repair what it finds. If something has to stay, exclude it by its rule and its place, with the reason beside it. Where axe cannot decide whether the contrast is enough, the output of the test names the place, and the test does not fail: look at it yourself. A program finds only a part of the problems, so also try a new screen with the keyboard.
- After 20 failed sign-ins from one address the server refuses more for a while. A test that fails to sign in on purpose sends an `X-Forwarded-For` header with a random address, as in `session.spec.ts`.

### Sample database

`e2e/sample/shop.sql` creates `shop`, a fictional shop with data from July 2024 to June 2026. It is the same on every run, so tests can compare exact values, but "the last 30 days" is empty. Plotgres reaches it at host `postgres`, with or without TLS. `reader` can only read, `writer` can also write, and neither can read `salaries`.

- `customers`, `products`, `orders` and `order_lines` are linked by foreign keys. `customers.referred_by` points to its own table, and `warehouse.returns` has a composite key.
- `events` has 500,000 rows, with a `session_id` too large for a JavaScript number. All events of a session have the same customer, or none.
- `monthly_sales` is a materialized view, and `"Kundenwünsche 2025"` has names that need quotes.
- Some `orders.note` contain HTML, line breaks or a spreadsheet formula.

Never use `now()` or `random()` there. Changing existing data can break tests that compare values.

## Web app

- What things are called, and how a text, a button and an error are written, is in [Words and writing](writing.md).
- The folders of `web/src` are in layers, and import only from their own and from those below: `web/layers.js` lists them, and `pnpm lint` checks it. Put a new folder there. If a lower layer needs something from a higher one, move that down, usually to `app`. The few files that do not follow this yet are listed beside the layers. Tests may import everything.
- `SessionGate` shows the setup or the sign-in in place of the page, without another address. When a session ends, it asks for the password in a dialog, so the page behind it keeps its state. Pages get the user and the API client from `useSession`. The client belongs to that user: once someone else signs in at the same browser, the server refuses its requests and the page changes to the new user.
- `/sign-in/<provider>` has the button that goes to an identity provider, and `/sign-in/<provider>/callback` receives its answer. Both are outside of `SessionGate` too. When a session ended, a provider opens in another tab, and this one notices the new session.
- `/choose-password` is outside of `SessionGate`, because a link to choose a password must work whoever is signed in at that browser. Its requests name no user.
- Load something with `useResource` and show it with `ResourceView`, which has the loading and error states. There is no cache and no state library: what the server says is loaded again when a page opens. It is also loaded again when the role changes, and after a change to a lower one the old answer is not shown meanwhile. An answer of 403 or 404 also removes it. If a change is refused like that, pass the error to `fail`, so that nothing about a person stays on the screen of someone who may not see it any more.
- People go on working while a request runs. What an answer does when it arrives goes through `app/late.ts`: `useLatest` tells whether it still counts, `settle` keeps the fields that were changed meanwhile, `holdFocus` does not take the focus from someone who went on, and `usePageNavigate` does not move someone who already left. A form that is left after saving puts its fields in `FormFields`, which cannot be edited while it saves.
- Every result of a query carries what it is about: the connection, the SQL or the version of the question, and the values. For a saved question the server says which version ran. If it is newer than what the page has, the page loads the question again and shows the rows with it. Only `runs/answer.ts` compares that with what is on the screen. Rows of earlier SQL or values are marked. Those of another connection, or of another version in a card, are not shown.
- Unsaved questions and unsaved changes of a dashboard stay in the session storage of the tab, see `useKeepDraft` and `session/drafts.ts`. They are removed on saving, on discarding and on signing out, then in every tab. A sign-out removes only what was written before it, and `session/tabs.test.tsx` lists the orders in which tabs can sign in and out. If the question or the dashboard was deleted or may not be changed any more, `UnsavedQuestion` and `UnsavedDashboard` offer them as a new one. If the browser cannot store them, a message says so and they stay in memory until the tab is reloaded. Dashboards and other forms also ask before they are left with `useUnsavedChanges`.
- Every kind of question is saved, restored and deleted by `useQuestionDraft` and `QuestionControls`. `SqlQuestion` and `BuilderQuestion` add only how it is asked.
- The server knows what a definition of the builder can have: `builder/choices.ts` has its answer. Do not repeat these rules in the web app. Changes to a definition are functions in `builder/definition.ts`. They keep the sorts at their columns.
- An answer of the builder follows each change, unless the last one was slow or was cancelled. Then it waits for Run. So does unsaved work that was made on another connection than the one that was chosen now: `isMoved` in its draft says so. A query that is already slow is not replaced by a change.
- What runs, exports or saves with the values of fields goes through `useSettling` in `editor/settling.ts`, and its button has `takesTyped`. It takes over what is typed, and waits for lists that depend on it. The action gets the values that count, and must use what the page has then and not what it had when the button was pressed.
- Hide what the role or the access level does not allow, but only as a courtesy: the server decides.
- Cancelling a query closes its connection, which works with any number of instances. `runs/run.ts` reads every result, also the lines that say what a query waits for. A dashboard runs at most 3 cards at once on each connection and 5 in all, see `dashboards/useCardRuns.ts`. The others wait in the browser.
- Show a long list with `PagedView`, which loads more on request. On the server, `server.Cursor` marks where a page ended.
- Pages that need the editor, charts or the grid are loaded with `lazy` in `routes.tsx`. The lists and the sign-in are part of the first load.
- `web/loading.ts` joins small modules that several pages share, and has a limit for how much a first visit to each kind of page may load, in files and in bytes. The build fails above it. Load a new part with `lazy` if it can come later, and raise the limit only if it is worth the wait on a slow phone. [ADR 62](adr/0062-files-of-the-web-app.md) says how it works.
- `routes.tsx` asks who is signed in while the code of the first page loads, and `SessionGate` takes that answer, see `api/ahead.ts`. Only the first request does this. The code that draws a chart is in `charts/code.ts`, and a dashboard loads it as soon as it knows the kinds of its cards.
- The values of the filters of a dashboard are only in the address, and `dashboards/filters.ts` reads them. A name of a filter has no hyphen, so an address can have other settings whose names have one.
- Dashboards are drawn with CSS. Only editing them loads react-grid-layout. It cannot move cards with the keyboard, so `dashboards/layout.ts` does, with the same rules.
- Colours, spacing and type come from the variables in `web/src/styles/tokens.css`. Each colour has a light and a dark value. The browser follows the system setting unless the user chose light or dark. `tokens.test.ts` checks contrast, in every theme, and that chart colours can be told apart with colour vision deficiency.
- `tokens.css` has the colours of Butter. For another [theme](daily-use.md#colour-themes), `theme/derive.ts` works them out from three, and `theme/colors.ts` sets them on the root element. [ADR 47](adr/0047-colour-themes.md) says why. A new colour that is not the same in every theme goes into both files, and `tokens.test.ts` compares them. What draws with colours itself, such as a canvas, reads them again when `useColors` changes. What is on the rail uses `--color-rail-accent` for the accent. A selected line has `--color-selected-mark` too, because its ground alone is only a grey in some themes. What is filled with the accent has `--color-accent-outline`, and selected text uses `--color-selection`, because an accent can be as dark as the sheet.
- `public/theme.js` runs before the first paint. It has the last colours from the local storage, because nobody knows yet who is signed in, and accepts nothing but colours. A page for people who are not signed in needs its address there: `colors.test.tsx` looks for those that are missing. `SessionGate` shows the colours of whoever is signed in, and removes them with the sign-out.
- A new ready theme goes into `theme/themes.ts`, `internal/themes/themes.go` and a migration for the check of `users.ready_theme`.
- `make dev` serves a gallery of all components with test data at `/gallery`. Production builds do not contain it. `/status` shows whether the server is ready, without signing in. To check the compiled and compressed result under the real content security policy, run `pnpm build:gallery` in `web`, then build the binary with `go build -tags webapp ./cmd/plotgres` without another `make build`.
- `AppShell` has two layouts: `page` for lists and forms, `workspace` for screens made of panes, which get the full height and width. Lists of things to open use `ListTable`, one line each.
- The shell is a rail, a column beside the page and the line of open tabs. The current tab is the title of the page, so pages put their title, their status and their buttons there with `PageHeader`, and a workspace its panes into the column: see `shell/frame.ts`. All of it is inside `<main>`. Without the shell, as in tests of one page, `PageHeader` shows them itself. Below 48rem, which is also a wide window at 200 %, `useWide` is false: the navigation is at the bottom, and a query and its result take turns.
- Four grounds replace lines: the frame, a quiet sheet, a white sheet or cards, and what floats. `data-sheet="quiet"` on a part of a page gives its sheet and its tab the quiet ground, for cards to lie on.
- The shell loads the lists of dashboards, questions and folders once and shares them with `useDashboards`, `useQuestions` and `useFolders`. What is done with an item in a list goes through `useItemActions`, whose dialogs load when they are needed.
- A link to a question or a dashboard can be dropped on whatever uses `useDropTarget`. There has to be a way with the keyboard that does the same. Open tabs are kept in the session storage, and what was opened last in the local storage. Both have only addresses. The names come from the lists, which know what a person may see.
- Keys that act on the page are declared with `useShortcuts`, listed in `shell/shortcuts.ts`, and shown on their button with `keys`. They do nothing while somebody types or a dialog is open.
- Charts and the results table are large, so import `charts/Chart` freely, but load `results/ResultsTable` with `lazy`.
- Values from a database are untrusted text. Never build HTML from them, and do not convert numbers: use PostgreSQL's text except to place a mark in a chart. `charts/decimal.ts` adds them up exactly, and `charts/format.ts` writes them in the language of the browser.
- The server gives the columns of a built question a `title` and a `period` for people, see `internal/builder/headings.go`. Show `headingOf(column)`, and send, save and copy the `name`. `results/readable.ts` and `internal/readable` write the dates of a period, and `results/readableCases.json` has cases for both.
- `results/looks.ts` decides what the settings of a table do: which columns there are, where a cell leads, its colour and how it is written. `internal/questions/table.go` and `links.go` do the same for reports, files and visitors, and `results/tableCases.json` has cases for both. Every address of a cell comes from `addressOf`, and every link in a cell from `results/links.tsx`.
- Names decide the colours of groups and slices, see `charts/colors.ts`. Columns have those of the palette in their order. Colours that look alike with colour vision deficiency are not given to neighbours, nor to any two of up to four series. Names that a filter leaves keep theirs all the same.
- Bars that compare one number of things with names are a list of HTML, `charts/Bars.tsx`. They need no ECharts, and everyone can read them. The names of slices are a list too.
- `charts/events.ts` decides where a chart shows events, and `events.test.ts` has the cases around a change of the clocks. A page gives them to its charts with `EventsContext`. `EventLines.tsx` draws them as buttons over the canvas.
- `charts/model.ts` decides what can be drawn. If a chart leaves out, combines or cannot place a value, it says so in a note.
- One API client, created with `createApiClient`, reacts to an ended session. Requests outside it would miss that.
- The content security policy forbids inline scripts and every other origin. Inline styles are allowed because the chart and editor libraries need them.
- Production files are compressed during the build. The binary contains the web app only when compiled with `-tags webapp`, so Go tests do not need a web build.
- pnpm refuses package versions younger than three days.
- `packageManager` in each `package.json` has the hash of pnpm, which Corepack checks when it builds the image. Dependabot does not update pnpm: run `corepack use pnpm@<version>` in `web`, `website`, `e2e` and `node`.

## The guides on a clean machine

`make quick-start` does what [installation](installation.md) and [getting started](getting-started.md) say, on machines on which nothing was installed before. Each is a container with a Docker of its own, so it needs a Docker that allows `--privileged`, and downloads the images each time. It takes about five minutes.

- Every command comes from the documents. Only the example database is made from `docs/examples/shop.sql` in the working copy, and not from the address in the text. `e2e/quick-start/run.ts` only says in which order, and what to replace where the text asks for it. If the text to replace is gone, or if an example is new and nothing follows it, the run fails.
- It uses the image `latest`, as readers do: once with Compose, once with a PostgreSQL 18 that is there already, once with a database that Plotgres shares on PostgreSQL 14, and once without Docker, as a service of systemd on Debian. Each time it makes a backup, restores it, updates and removes everything.
- What people do in the browser is done with the API. The server that is there already has no certificate of a public authority, so that part uses a private network and `sslmode=disable`, as the document allows.
- A machine has all rights on your computer. So its Docker has only a socket and does not listen on the network, and a process of its own removes the machine however the run ends, also with Ctrl-C or with its terminal. The run checks both.
- `make quick-start PARTS=without-docker PROGRAMS=bin/programs` follows only one part, with programs that you built. Without `PROGRAMS` it takes those of the newest release. Nobody follows the part about macOS, which needs a Mac.
- `quick-start.yml` runs it once a week, and by hand: `gh workflow run quick-start.yml`. No pull request waits for it. Run it yourself when you change one of the two documents.

## How quick it is

`make measure BEFORE=image AFTER=image` compares two versions of Plotgres, by default the newest release and `plotgres:dev`. It fills each one with 10,000 questions, 500 dashboards and 41 people, and prints a table. It takes about five minutes, and removes its containers at the end.

- `PARTS="pages cards crowd turns"` chooses what is measured: what a page loads in a browser, how often a card waits for the database of Plotgres, 40 people who open a dashboard at the same moment, and how long somebody new waits.
- **Bytes, elements of the page, files, round trips and the order of queries** are the same on every computer, so these are what to compare. The seconds are not. For them both versions take turns, `REPEATS` times (5), and only the two medians of one run can be compared.
- Both servers have one processor. In the part with 40 people, each round trip to the database of Plotgres takes 5 ms longer, as if it was on another machine.
- It uses three ports from `MEASURE_PORT` (8092) on, and the browser of Playwright, or the one at `BROWSER_PATH`.
- `make measure-browser` is the same with other parts, for what people wait for in the browser, see [below](#in-the-browser).
- Nothing in CI runs it. `TestCardNeedsFewRoundTrips` has a limit for the round trips of a card, and `TestCardOfVisitorNeedsFewRoundTrips` for one of a visitor, so that they do not become more unnoticed. If it fails, look for a statement that could go with others: a `pgx.Batch`, and `store.SendLast` for the last one of a transaction.

### In the browser

`make measure-browser BEFORE=image AFTER=image` opens a dashboard of 24 cards in Chrome, whose queries take 0.2 seconds each. It takes about two minutes on a quiet computer, and with all parts and more turns several times as long: `PARTS="routes start board filter result slow" REPEATS=5`. The table has the median of `REPEATS` turns (3), and in brackets the lowest and the highest value if they differ.

| `PARTS` (`routes board filter`) | What it measures |
|---|---|
| `routes` | JavaScript and styles that the most important pages load when they are the first one |
| `start` | Opening the dashboard with an empty cache and again: JavaScript and styles as they were sent, and when the first chart, the cards on the screen and all cards are drawn |
| `board` | On a desktop and on a phone: the same times, the memory of JavaScript, the work of the page, canvases and elements. Then someone opens it and scrolls to its end at once |
| `filter` | A changed filter, at the top and at the end of the page, and 10 quick changes: how many requests and queries begin, and how many of these PostgreSQL stopped |
| `result` | 20,000 rows as a table and as a chart |
| `slow` | `start` with a processor that is 4 times slower and the values of Chrome for "Slow 4G" |

- **Bytes, canvases, elements, requests and the order of the cards** hardly depend on the computer. "Queries for other cards before the last of these" is the best figure for the order: it counts what ran first although nobody could see it.
- **Times and memory do.** A difference that is smaller than the values in brackets are apart says nothing. Close other programs, and raise `REPEATS`.
- The log of PostgreSQL says how many queries began and were stopped, because a request that the browser gave up can still run there.

## Known vulnerabilities

CI looks for known vulnerabilities in the Go code, in the packages of `web`, `website`, `e2e` and `node`, and in the image. `scripts/scan.sh` decides what to do about them:

| Vulnerability | Pull request | Once a week |
|---|---|---|
| Ships with Plotgres, matters and has a fix: Go code that Plotgres calls, or a high or critical one in the `dependencies` of a `package.json` or in the image | Fails | Fails |
| Any other with a fix, for example in a development tool | Warning | Fails |
| Without a fix | Warning | Warning |

An advisory can appear at any time, so a pull request fails only for what reaches users and can be repaired. A development tool sees only our own files, and waiting a few days for its update is safe. The weekly run (`scan.yml`) looks at `master` and at the newest published image. It blocks nothing, and GitHub tells the person who last changed its schedule when it fails. Pushes and releases are not scanned, because an advisory must not stop the publication of a version, which may itself be the fix.

If a pull request fails, update the package, in the same pull request or in one of its own. If a package that you do not use directly holds back the update, add an override to `pnpm-workspace.yaml`. To accept a vulnerability that does not affect Plotgres, add it to `.github/scanner/accepted.txt` with a reason and a date. After that date it counts again.

If a scan cannot run, a pull request only gets a warning, unless it changes the scanner or something that can break it.

## What CI runs

A new commit in a pull request stops the runs for the commit before it. Every run begins with the check **Plan** and ends with **Required**:

- **Plan** looks at the changed files and decides what runs. Its summary says what, and why. Documents need only the website. A file that no rule knows makes everything run. So does every push to `master`, except for the website: its own workflow checks and publishes it, if something changed that it shows.
- **Required** passes if every check passed that the plan asked for. It is the only check that the rules of `master` need. [ADR 66](adr/0066-one-required-check.md) has the reasons.

| Check | What it does |
|---|---|
| Lint / Go, Lint / browser tests, Web app | Lint, types, the tests of the web app, and known vulnerabilities |
| Unit tests | Tests in Go that need no database |
| API tests | The tests of `cmd/plotgres`, with a real PostgreSQL |
| Package tests | Those of all other packages |
| Browser tests | The [end-to-end tests](#end-to-end-tests), and a few of them once more with Plotgres below a path |
| Images, Helm chart, Terraform module, Programs, npm packages | Build and try what people install |
| Website | Builds the website and checks its links. If something changed that the demo is made of, also the demo and its tests |
| Publish | Only on `master` and for a version |

The API and package tests run in several kinds. The plain one has the newest PostgreSQL and looks for data races (`-race`), which is slow. **Other schema** is a name that needs quotes, with Plotgres below a path.

### Versions of PostgreSQL

Plotgres supports PostgreSQL 14 to 19. `versions` in `scripts/checks/plan.mjs` has the list, and `compose.test.yaml` a server of each.

| What | Versions |
|---|---|
| A pull request | 19 |
| A pull request that changes the query builder, the schema browser, foreign tables, how queries run, or the migrations | 19 and 14 |
| A pull request that changes `compose.test.yaml` | All |
| A push to `master`, and a version | All. No image is published before each of them passed |

- **To run all of them for a branch**, start CI by hand: `gh workflow run ci.yml --ref BRANCH`.
- **If `master` fails**, a workflow opens the issue "master is red", with the jobs that failed. GitHub tells the owner of the repository. The issue closes itself when `master` is green.
- **A new version** is one more number in `versions`, two servers in `compose.test.yaml`, and the version of `compose.dev.yaml`, `compose.e2e.yaml` and the scripts that start a PostgreSQL.

### Change what runs

Everything about this is in `scripts/checks`, and `make test-checks` tests it.

- **A new folder** makes everything run until `rules` in `plan.mjs` says what a change in it can break. If a test reads a file from somewhere else, such as a guide, the rules need that too. For most of them, a test says so.
- **A new job** belongs into `checks` in `plan.mjs`, into the list of `required` and, if a version must not be published without it, into that of `push-image`. It asks the plan with `if: contains(fromJSON(needs.plan.outputs.jobs), …)`. A test fails if one of these is missing.
- **More parts** are a number in `plan.mjs`. Each part also needs about a minute to start, and GitHub gives us 20 jobs at once.
- **A new test** needs nothing. `parts.mjs` puts each into exactly one part, so that all take about the same time by `times.json`. The workflow **Times of the checks** renews that file once a week if the parts become uneven. `scripts/update-check-times.sh --print` does it on your computer.
- **A workflow that changes `master`** uses `scripts/change-master.sh`. Nobody can push there without the check **Required**.

### Their database

- Their PostgreSQL does not wait for the disk (`fsync=off` and similar), does not compile queries (`jit=off`) and accepts 300 connections. This is only for tests: a crash destroys the data. `make db-up` has the connections, but keeps its data safe, so the tests are slower there. If that is a problem, start a PostgreSQL with the settings in `compose.test.yaml` and set `PLOTGRES_TEST_DATABASE_URL`.
- They have PostGIS, from the images `postgis/postgis`. `compose.test.yaml` names them with their digest, and the automatic updates renew it. A new version of PostGIS or PostgreSQL is a change by hand.
- 8 tests run at once in each package, because most tests wait.
- The machines of GitHub differ: the same tests can take almost twice as long on another one, and `timeout-minutes` leaves room for that. If the jobs come near it, look for what waits with `go test -json` before you raise it.

If a run is complete but GitHub still shows one of its jobs in progress, and the steps of the job are all done, GitHub lost its end. Run the workflow again. Nothing in the workflow causes this.

## Website

The public website, <https://plotgres.com/>, is built from `website` with [Astro Starlight](https://starlight.astro.build). Its documentation is the Markdown in `docs`, so write for both GitHub and the website:

- Start each file with one `#` heading, which people see on the page. After it comes a comment, which GitHub hides, with a `title:` and a `description:` for search results and for the tab of the browser. Look at the first lines of any file. Write them for someone who has a question and does not know Plotgres, say only what is on the page, and end no sentence in the middle. Without "Plotgres" in it, the title gets it at its end. `make site-check` checks that both are there only once, and their lengths.
- Link to other files with relative paths, also to source files: `[config.go](../internal/config/config.go)`. The build fails if the file does not exist.
- Mermaid diagrams are drawn during the build. An `accTitle:` line describes the diagram to people who cannot see it. Flowcharts, state, sequence, class and entity relationship diagrams work.
- Add new pages to `website/sidebar.ts`. The build fails if one is missing. That list also decides what is in the sitemap, `llms.txt` and the structured data. An address never changes afterwards, so choose the name of the file well. Files in `docs/adr` and `docs/research` stay on GitHub, and links lead there.
- Give each code block its language. `make site-check` parses `sh`, `yaml` and `json`. Write "Save this as `compose.yaml`" before a Compose file: `docker compose config` then checks it, and an override together with the file that it extends.
- `docs/guides` answers questions that people also have without Plotgres. Each guide has something that they can use without it, and its SQL and commands were tried on PostgreSQL 14 and 18. Facts about other products have a link and the day on which someone read them. There is no page that only says the same with other words, for a search engine.
- Programs can read each page as Markdown, at its address with `index.md` behind it. `llms.txt` lists them all, [as proposed](https://llmstxt.org), and `llms-full.txt` has the text of those for users.
- The website allows no request to other hosts: no remote fonts, images or scripts.

`make site-dev` shows the website at http://localhost:5200/ and follows your changes. Only its search needs a full build. Every pull request runs `make site-check`, because renaming any file can break a link. A push to `master` that changes the website or what it shows publishes it.

### The demo

<https://plotgres.com/demo/> is the whole of Plotgres in the browser: the server as WebAssembly, and PGlite in the place of PostgreSQL. [ADR 15](adr/0015-demo.md) explains how. It is built from the same source, so new features reach it by themselves.

```sh
make demo site
make demo-test
make demo-up
```

The first command builds the demo and the website around it. The second tests it in Chrome, and with `DEMO_BROWSERS="firefox webkit"` in others that Playwright has installed. The last one shows it at <http://localhost:8091/demo/>.

- `internal/demo` connects the server with JavaScript, and `web/demo` has the page, the workers, the shop (`shop.sql`), its support (`support.sql`) and the example questions (`example.ts`), and two people who see other rows (`people.sql` and `people.ts`). `bridge.ts` lets the shop read the support, in the place of `postgres_fdw`. `web/src/demo.ts` is the only place where the web app knows about it.
- If a change of the API breaks what `example.ts` sends, the test fails: adapt it there.
- A request must not take a second connection to the metadata while it has one, for example by using the pool inside `store.InTx`. The demo has only one and would wait forever.
- What visitors made stays in their browser when a new version is published, and migrations run there as in an installation. If the SQL of the databases, `support.ts`, `example.ts`, `people.ts` or the major version of PostgreSQL in PGlite changes, the demo starts again for them, because old questions or files may not fit. `storeMark` in `web/demo/vite.config.ts` decides this.
- The first dashboard leads visitors through three steps. `demo.spec.ts` follows them with a mouse, a finger and the keyboard, and `shop.test.ts` checks what the text says about the data.
- `support.sql` makes tickets in which something can be found, such as a product that often breaks. A test calculates the numbers of the questions a second time from the single tables.
- The demo is built without a few large areas that nobody can reach in it, see `cmd/plotgres/heavy.go`. If you change what the rest calls there, change the file for `js` beside it too. `make demo` prints how large each file is.
- At the end `make demo` opens the demo in Chrome, or in the Chromium that `CHROME` names, and takes the pictures that visitors see while it loads. `website/scripts/demo-pictures.ts` waits for a figure and two charts of the first dashboard by name.
- `renew.js` loads the page again if a visitor still has an old one, whose files are gone. `e2e/demo/server.ts` can be such a website, see there.
- `web/demo/licences.ts` publishes the licences of everything in the demo as `licences.txt`, with the parts that [the program](#programs-without-docker) has too. The build fails if a package has none, also for packages inside the JavaScript of PGlite. It cannot know which libraries are inside its WebAssembly or were copied into its source, so check the list `insidePGlite` when you update it.

### Its pictures

**The pictures of Plotgres are taken again whenever the website is published**, from a container with the same code. So they always show the present interface. `make site-images` does the same on your computer. It needs Docker and Google Chrome:

- `scripts/website-images.sh` starts Plotgres as the [installation](installation.md#with-a-new-postgresql) says, with the [example](getting-started.md#the-example) of the guide, and removes both afterwards. The commands and the Compose file come from these documents, so a mistake in them is noticed too.
- `website/scripts/images.ts` makes the questions and the dashboard, also with the data and the SQL of two of the guides, and says what is on each picture. It waits until a page shows what it should. If something is missing, it fails, and the website is not published.
- `make site-images SITE_IMAGE=ghcr.io/sealos/plotgres:latest` takes them from an image that is there already.

`docs/images` has the pictures for people who read the guides on GitHub, and for a website that you build yourself. They can be older. Commit new ones when the interface looks different. The README shows the one of the website.

## Screenshots in pull requests

A pull request that changes what people see shows it in its Artifacts tab. Put the images or short videos in a folder outside the repository, then run:

```sh
gh extension install github/gh-pr-artifact # Once.
scripts/publish-screenshots.sh <pull request> <folder>
```

- Name pairs `sign-in-before.png` and `sign-in-after.png`, or `sign-in-light.png` and `sign-in-dark.png`, to show them side by side.
- Running it again replaces the artifact, so publish again after changing the interface.
- The repository is public. Use only made-up data, and check every image for real names, addresses and hosts first.

## Updates of dependencies

Dependabot proposes updates every week: Go modules, npm packages, images and GitHub Actions. A version must be at least 3 days old, unless it closes a known security hole.

- **Minor and patch versions** are merged by themselves once the check **Required** has passed. This includes steps such as 0.4 to 0.5.
- **Major versions** come one by one and wait for a maintainer.
- **GitHub Actions** wait for a maintainer too, because GitHub does not let a workflow change workflows.
- If somebody adds a commit to an update, it also waits.

This changes `master` and the image `edge`, never a release: a maintainer decides when to publish a version. GitHub starts no other workflow after such a merge, so `edge` and the release pull request follow with the next change that a person merges.

## Container images

CI publishes images for amd64 and arm64 to `ghcr.io/sealos/plotgres`, after every other check has passed.

| Tag | Contents |
|---|---|
| `latest`, `1.2.3`, `1.2` | Releases, see below. |
| `edge` | The newest commit on `master`. It may be broken or change its database schema in ways that need a fresh database. |
| `sha-<commit>` | One commit on `master`. Commits that follow each other quickly may be skipped. |

Each image comes with a list of its contents and a record of how it was built. Images, charts and [programs](#programs-without-docker) are also signed by the workflow that built them. See [how to check them](security.md#check-what-you-install).

## Programs without Docker

`scripts/build-programs.sh` builds an archive for Linux on amd64 and arm64 and for macOS on arm64, with the program, the licences and `cmd/plotgres/README.txt`, and the file `SHA256SUMS`. It uses the `Dockerfile` of the image, so the program for Linux is the same file as in the image, byte for byte. `push-image` compares them. Everything is made in images with a fixed digest, and the times in the archive are that of the commit, so everybody who builds the same commit with the same version gets the same archive.

`plotgres version` prints the version. It comes from the build argument `VERSION`, the tag. Everything that is not a release says `development`.

The image and the archives have `THIRD-PARTY-LICENSES.txt`, because whoever passes on a copy of other software has to pass on its licence. `scripts/go-licences.sh` writes the part of Go and of the modules that are in the program for that platform, and `web/licences.ts` that of the packages in the files of the web app. The demo uses both too. The build fails if something has no licence, or one that is not on the short list in these two files. They allow licences that ask only for their text and the file `NOTICE`, which is included. Before you add another, read what it asks for: MPL-2.0 also wants a way to the source.

The job `programs` builds the archives, and three more programs that are only in [the npm packages](#npm-packages), and `try-programs` starts those for Linux, each on its own kind of machine. It runs in a container without anything else, with the oldest and the newest PostgreSQL that `plan.mjs` names, in a pull request usually only the newest: setup, sign-in and one question. Nothing tries the program for macOS on GitHub, which can take hours to find such a machine. **So try it on your own Mac before a release**, with `scripts/test-program.sh`. The programs for macOS have no certificate of Apple and are not notarised, which costs an account at Apple. [Installation](installation.md#macos) says what that means.

## npm packages

[In a Node.js application](node.md), the server runs as a Go program that the package starts, or as WebAssembly in a worker thread where that is not possible. [ADR 64](adr/0064-in-a-node-process.md) says why and how. Both have the same source, so new features reach them by themselves. Nothing publishes the packages yet.

- `node/packages/core` has the server and the two forms of the handler: `node.ts` for the request and response of Node, and `web.ts` for those of the web standards. Both use `exchange.ts`. `choice.ts` decides which version runs. `program.ts` starts the program, and `worker.ts` is the thread with the WebAssembly: both take the messages of `messages.ts`, so **a new kind of message needs both**, and also `internal/nodepipe` and `internal/nodehost`. The other packages are adapters for one framework each. They have no dependency, and only what the framework needs.
- The packages with the programs, such as `@plotgres/linux-x64`, have no source here: `node/scripts/pack.ts` makes them from the archives of `scripts/build-programs.sh`. So they have the same programs as the release, byte for byte.
- The program for the packages is the usual one with the command `in-node`, which is not in its usage. It speaks with Node through its standard input and output (`internal/nodepipe`), opens no port, and ends when Node does. **Nothing else in the server may write to the standard output.**
- **Every connection to the outside goes through `internal/sockets`**, because Go's `net` package connects only within the program in WebAssembly. Use a `pgdial.Dialer`, which does so. An `http.Client` without a dialer does not work in WebAssembly, which is better than one that nobody checks.
- The build tag `nodehost`, together with `GOOS=js`, chooses the files for Node: `node_js.go` in `cmd/plotgres` and `internal/sockets`. Without the tag, `GOOS=js` is the demo. A test checks that no other program has either.
- A new setting belongs in `node/packages/core/src/settings.ts` too, or a test fails.
- `scripts/build-packages.sh VERSION FOLDER` builds all of them with one version, that of Plotgres, each in a folder. Without folders of programs after these two, it builds those too. `order.txt` names the folders in the order in which they can be published.
- `make test-packages` installs the packed files into an empty folder with npm, and runs small applications there, one for each framework, with the same check (`node/test/check.ts`). `whole.test.ts` goes through everything that Plotgres connects to. `make test-packages TESTS=next.test.ts` and `nestjs.test.ts` are apart, because these two bring hundreds of packages. Add `TEST_PATH=` in front to test at the root of the host, and `TEST_RUN_AS=webassembly` to test the WebAssembly in place of the program. `program.test.ts` is about the start and the end of the program, and what others on the machine can see of it.
- `make test-packages-systems` installs the core in containers in the ways in which people do it, and in which it goes wrong: Alpine, pnpm, Yarn with Plug'n'Play, without optional dependencies, with `node_modules` of a Mac, and as another user. `PLATFORM=linux/amd64` in front chooses the processor.
- `KEEP=1` leaves the folder with the installed packages, to look at something.
- CI also starts the packages on Windows, with the PostgreSQL that the machine has. Nobody has tried them on a Windows desktop. The workflow `npm-on-mac.yml` does so on a Mac with Intel, once a week and when you start it by hand, for example for a branch.
- `node node/test/measure.ts` compares them with the program.

## Releases

Pull requests are squashed, and their title becomes the commit on `master`. It starts with a type, which CI checks:

| Title | Effect on the next version |
|---|---|
| `fix: keep filters after a refresh` | Patch |
| `feat: add pivot tables` | Minor |
| `feat!: require PostgreSQL 15` | Major, or minor before version 1.0. Explain what to do in the pull request. |
| `docs:`, `refactor:`, `test:`, `build:`, `ci:`, `chore:`, `perf:` | `perf` is a patch, the others have none |

Write titles for the people who read the changelog. After each merge, release-please updates a pull request that contains the next version and its changelog. It also sets the version of the Helm chart and of the Terraform module, which is always that of Plotgres, and the numbers in the documents that `release-please-config.json` names. Merging that pull request [releases the version](#what-happens-when-a-version-is-released). The checks of the release pull request wait until a maintainer approves them on GitHub, because a workflow created it.

### What happens when a version is released

GitHub locks the files of a release when it is published, and [recommends](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) to create a draft, attach all files, and then publish it. So the release is a draft until everything else is there. Only people who may write to the repository see a draft.

| | Step | If it fails |
|---|---|---|
| 1 | `release.yml`: release-please creates the tag and the draft with the changelog, and starts CI for the tag | If the step of release-please failed, run the job again. Do not leave it, or the next push to `master` does the same. If two drafts are there afterwards, delete one. If only the start of CI failed, running it again does nothing, so start CI: `gh workflow run ci.yml --ref v1.2.3` |
| 2 | `ci.yml`: all checks, as for `master`. `programs` builds the archives, and `try-programs` starts them | Nothing is public. Run the failed jobs again |
| 3 | `push-image` uploads the images without a version, and refuses a tag that is not on `master` | The same |
| 4 | `find-draft` has looked for the draft, right at the start. `attest-programs` signs the archives, and checks the signatures with the command of the installation | The same |
| 5 | `attach-programs` uploads the archives to the draft, downloads them again and compares them | The same. It replaces what is there |
| 6 | `publish` signs the images and gives them their versions, also `latest`. **From here on, the version is public as an image** | Run the failed jobs again. The version of an image is set last, so one that has it is complete and stays |
| 7 | `publish-chart` signs and publishes the chart to `oci://ghcr.io/sealos/charts/plotgres`. `publish-image-sizes` writes the sizes of the images into the draft | Run the failed jobs again |
| 8 | `publish-release` checks the tag and the files again, and publishes the draft | Run the failed job again. The release is still a draft, and complete |
| 9 | `start-benchmark` starts the [benchmark](benchmarks.md#the-runs) for the tag. No release waits for it | Nothing is missing. `gh workflow run benchmark.yml --ref v1.2.3` starts it by hand |

"Run the failed jobs again" is **Re-run failed jobs** on the page of the run. It works for 30 days, and as long as the archives of the run are kept. After that, or if in doubt, `gh workflow run ci.yml --ref v1.2.3` starts from step 2. What is already published stays as it is.

What makes this safe:

- **A draft has no tag, but release-please needs one.** Its [documentation](https://github.com/googleapis/release-please/blob/main/docs/manifest-releaser.md) says about `draft`: "By default, GitHub does not create a Git tag for draft releases until they are published." Without the tag, it would put every change since the beginning into the next changelog. CI also runs for the tag. So `release-please-config.json` has `force-tag-creation` next to `draft`: the tag is created first, then the draft. If the tag is already there, a second attempt goes on with the draft.
- **A tag that a workflow creates starts no CI.** [GitHub](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow) makes an exception for `workflow_dispatch`, which `release.yml` uses.
- **GitHub accepts several drafts for one tag.** This can happen if release-please fails between the draft and the label of its pull request. The next run then makes another draft, also one for a push to `master`. `scripts/release.sh` then stops and shows their addresses. Delete all but one, not the tag, and run the failed jobs again.
- **The address of a release answers only when it is published.** The [REST API](https://docs.github.com/en/rest/releases/releases) shows drafts only in the list, and only to a token that may write. So the jobs that need the draft have `contents: write`, and those that sign do not.
- **Until it is published, the tag is not locked.** So the last step compares it with the commit that was built.

`node scripts/test-release.mjs` tests `scripts/release.sh` with an imitation of GitHub. CI runs it for every pull request, because the script itself runs only for releases.

### When you release

1. Look at the last run of CI for `master`: it must be green. It has built the same programs and started those for Linux. Try the one for macOS on a Mac: `scripts/build-programs.sh development FOLDER darwin/arm64`, then `scripts/test-program.sh FOLDER/plotgres_darwin_arm64.tar.gz development 18`. So what is new at the release is only the signature, the draft and the publication.
2. Approve the checks of the release pull request, read its changelog and merge it.
3. In **Actions**, the run **Release** must be green after a minute, and a run of **CI** for the tag must have started. On the page of the releases there is one draft, which only maintainers see.
4. CI takes about 20 minutes. If a job fails, read its error, and see the table above.
5. When it is green, look at the release: it says **Immutable** and **Latest**, and has four files and the sizes of the images. Try one: `gh release download v1.2.3 --pattern 'plotgres_linux_amd64.tar.gz'` and the [command for the signature](security.md#check-what-you-install).

If a job fails because of a mistake in the repository, running it again does not help: CI for a tag uses the files of the tag.

- **Before step 6**, give up this version: delete the draft, keep the tag, correct the mistake on `master` and release the next version. Never move the tag.
- **If `publish` or `publish-chart` cannot succeed**, give it up in the same way. Images that already have the number stay, and nothing announces them. `latest` can point to them until the next version is out, so do not wait with it.
- **If only the sizes or `publish-release` cannot succeed**, everything is there, so finish the version. On your computer, at the newest `master`, `scripts/publish-image-sizes.sh v1.2.3` writes the sizes, and `scripts/release.sh publish v1.2.3 <commit>` publishes the release. The commit is the one that CI built: `gh run list --repo Sealos/plotgres --workflow ci.yml --branch v1.2.3 --json headSha,conclusion,url`. Compare it with the merge of the release pull request on `master`. You can also write the sizes later, because GitHub does not lock the notes.

A tag that somebody pushes by hand has no draft, so `find-draft` fails, and CI signs and publishes nothing. If it is on `master`, its images are uploaded without a version, as for every commit. Versions come only from the release pull request.

The comment of release-please in its pull request links to the draft. That link stops working when the release is published.

### What never changes

Published versions never change. GitHub locks the tag and the files of a release, though not its notes, and CI refuses to replace an image or chart that has a version number. To correct a release, publish the next one. Only `latest`, `edge` and tags such as `1.2` move, always forward. To pin an image for good, use its digest.

CI publishes a version only if its tag points to a commit on `master`.

The repository needs these settings: releases are immutable, GitHub Actions may create pull requests, and squash commits take the title of the pull request. Without the second there is no release pull request; without the third, a pull request with a single commit takes the title of that commit and can be missing from the changelog. After the first release, make the package `charts/plotgres` public in its settings on GitHub: new packages are private, and nobody else could install the chart.
