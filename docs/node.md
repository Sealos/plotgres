# In a Node.js application

<!--
title: Run Plotgres inside a Node.js application
description: Run the whole of Plotgres as a part of a Node.js application, below a path such as /analytics, with Express, Next.js or another framework.
-->

An application in Node.js can have Plotgres as a part of it, for example at `https://example.com/analytics`. It is the whole of Plotgres, the server and the web app, in a thread of your process. There is no container and no other program. You need Node 22 or later, and one PostgreSQL database, version 14 or later.

```js
import express from "express";
import { plotgres } from "@plotgres/express";

const app = express();
app.use(plotgres({
  databaseUrl: process.env.PLOTGRES_DATABASE_URL,
  encryptionKey: process.env.PLOTGRES_ENCRYPTION_KEY,
  publicUrl: "https://example.com/analytics",
}));
app.listen(3000);
```

**The packages cannot be used from npm yet.** The names below `@plotgres` are reserved, but what is there does nothing. Until the first version, [build them yourself](#build-and-install-the-packages).

## When the container is better

[The container](installation.md) is smaller and faster, and nothing else runs in its process. Medians of 5 runs with the same PostgreSQL, on Linux on an Apple M-series processor:

| | In Node, with Express | The program alone |
|---|---|---|
| Memory at the start | 274 MB | 36 MB |
| Memory after 8 seconds of queries | 397 MB | 76 MB |
| Ready after | 0.8 s | 0.3 s |
| A chart with 4 rows | 4.6 ms | 1.7 ms |
| 50,000 rows | 119 ms | 61 ms |
| Queries a second, six at a time | 580 | 2,230 |

Express alone needs about 60 MB of that memory. The package is a download of 11 MB.

Use the container if:

- memory is short, or many people work at the same time. Plotgres uses only one processor here, but your application goes on in the meantime;
- whoever can change your application must not read what is in Plotgres, see [security](#security);
- your application starts again all the time, for example with each deployment. Everybody waits for a moment then, and running queries end.

## Your framework

Each package has a function `plotgres` that takes [the same options](#settings). It answers what is below the path of `publicUrl`, and leaves everything else to your application. So a path is only in one place.

| Framework | Package | Lines | Tested |
|---|---|---|---|
| Express 4 and 5 | `@plotgres/express` | `app.use(plotgres())` | At every change |
| Fastify 5 | `@plotgres/fastify` | `app.register(plotgres, {})` | At every change |
| Koa 3 | `@plotgres/koa` | `app.use(plotgres())` | At every change |
| Hono 5 | `@plotgres/hono` | `app.use(plotgres())` | At every change, with `@hono/node-server` |
| NestJS 12, on Express | `@plotgres/nestjs` | `imports: [PlotgresModule.forRoot()]` | At every change |
| Next.js 16, app router | `@plotgres/next` | [Below](#nextjs) | At every change |
| Only Node | `@plotgres/core` | `createServer(plotgres())` | At every change |
| Connect | `@plotgres/core` | `app.use(plotgres())` | Once, by hand |
| hapi, h3 | `@plotgres/core` | [Below](#other-frameworks) | Once, by hand |
| Elysia on Node | `@plotgres/core` | [Below](#other-frameworks) | Once, by hand. It does not tell the address of the client |
| Nuxt, SvelteKit, Astro, React Router, AdonisJS | `@plotgres/core` | [Below](#other-frameworks) | No. It should work |

**Add Plotgres before everything that reads or changes requests**: body parsers, helmet, compression. It sends its own security headers and compresses by itself, and reads each body with its own limits. What comes later in the application does not see its requests. If a parser was first, Plotgres puts the body together again where that is certain, as for everything that its web app sends. Otherwise it answers 500 and says so.

With Fastify and NestJS, the package takes care of the order, and closes Plotgres with the application. NestJS also waits at the start until Plotgres is ready. There, `app.enableShutdownHooks()` makes this true for signals too. `PlotgresModule.forRootAsync({ inject, useFactory })` takes the options from other modules.

With a path of its own, as in `app.use("/analytics", plotgres())`, Express works too, but [applications that sign in at the MCP server](reverse-proxy.md#applications-in-the-cloud) then do not find two addresses, which are at the root of the host. A path that is not the one of `publicUrl` is an error that names both.

### Next.js

Save this as `app/analytics/[[...path]]/route.js`. The folder is the path of `publicUrl`:

```js
import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres();
```

Next.js must not put Plotgres into its bundles, because Plotgres starts a thread from its own files. Without this, the build fails with `Can't resolve '../server/...'`:

```js
// next.config.js
export default {
  serverExternalPackages: ["@plotgres/core"],
  skipTrailingSlashRedirect: true, // Plotgres has the address /analytics/, and Next.js would redirect it.
};
```

- Plotgres starts with the first request. `next build` needs no database and no settings.
- **Next.js does not tell the address of the client.** Say where it is with the option `clientAddress`, a function that gets the request. See [the address of the client](#the-address-of-the-client).
- Next.js ends without telling Plotgres. Queries that run end with their connections.
- For applications that sign in at the MCP server, a second file is needed, `app/.well-known/[...path]/route.js`. It exports `GET` from the first one.
- It works with `next start`, with `output: "standalone"`, and on [hosts for functions](#serverless-hosts). The edge runtime cannot run it.

### Other frameworks

`plotgres` from `@plotgres/core` has two forms. With the request and the response of Node, call it as `analytics(request, response, next)`. With the `Request` and `Response` of the web standards, call `analytics.fetch(request, { clientAddress })`. `analytics.owns(pathname)` says whether an address belongs to Plotgres.

```js
// hapi
server.route({
  method: "*", path: "/analytics/{path*}",
  options: { payload: { output: "stream", parse: false, maxBytes: Number.MAX_SAFE_INTEGER } },
  handler: ({ raw: { req, res } }, h) => { analytics(req, res); return h.abandon; },
});

// h3
app.all("/analytics/**", (event) => analytics.fetch(event.req, { clientAddress: event.req.ip }));

// Elysia
new Elysia({ adapter: node() }).all("/analytics/*", ({ request }) => analytics.fetch(request), { parse: "none" });
```

These are not tested. SvelteKit, in `src/hooks.server.js`:

```js
export const handle = ({ event, resolve }) => (analytics.owns(event.url.pathname)
  ? analytics.fetch(event.request, { clientAddress: event.getClientAddress() })
  : resolve(event));
```

Nuxt has h3, Astro has `request` and `clientAddress` in an endpoint, and a resource route of React Router has `request`. A development server or a bundler must leave the package alone:

| | Setting |
|---|---|
| Next.js | `serverExternalPackages: ["@plotgres/core"]` |
| Vite, SvelteKit, Astro | `ssr: { external: ["@plotgres/core"] }` |
| Nuxt, Nitro | `nitro: { externals: { external: ["@plotgres/core"] } }` |
| esbuild, webpack, Rollup | `external` or `externals` |

If a development server loads your module again, there is still only one Plotgres in the process for each database and schema. With the same settings, it goes on. With others, the new one takes its place.

## Settings

Everything can be in the environment or in the code. The names in the environment are those of [the configuration](configuration.md#all-settings), and all begin with `PLOTGRES_`. If all is there, `plotgres()` needs no options.

| Option | In the environment | Meaning |
|---|---|---|
| `databaseUrl` | `PLOTGRES_DATABASE_URL` | Required. Database for the data of Plotgres |
| `encryptionKey` | `PLOTGRES_ENCRYPTION_KEY` | Required. 32 bytes in base64. Create it once, with `openssl rand -base64 32`, and keep a copy |
| `publicUrl` | `PLOTGRES_PUBLIC_URL` | Required. Where people open Plotgres, with its path |
| `memoryLimitMegabytes` | `PLOTGRES_MEMORY_LIMIT_MEGABYTES` | How much memory the server tries to stay below, from 50 to 4000. Node and the code of the server need about 230 MB more |
| `settings` | their names | Every other setting: `settings: { PLOTGRES_SMTP_HOST: "smtp.example.com" }` |
| `dueWork` | `PLOTGRES_DUE_WORK` | `route` or `off`, if Plotgres must not run [schedules](configuration.md#due-work) by itself |
| `cronSecret`, `cronSeconds` | `PLOTGRES_CRON_SECRET`, `PLOTGRES_CRON_SECONDS` | What a caller of the route sends, and how long a call can take |
| `waitUntil` | | For [hosts that stop between requests](#serverless-hosts): function that gets a promise for the work after an answer |
| `log` | | Function that gets each line of the log as an object |
| `onError` | | Function that learns that Plotgres could not start, or stopped by itself |

- What is in the code counts, then the environment, then the default. `undefined` in the code is like nothing.
- A setting and the one with `_FILE` at its end are one. If the code has either, the environment has no say.
- **Nothing else of the environment reaches Plotgres**, also not `DATABASE_URL` or `PGPASSWORD`. They can belong to your application.
- `PLOTGRES_LISTEN_ADDRESS` has no meaning here, because your application listens.
- `PLOTGRES_DATABASE_URL_FILE` is the path of a file with the address of the database.
- For TLS, Plotgres trusts the authorities that Node trusts. Add one with `NODE_EXTRA_CA_CERTS`.

**The database can be that of your application.** Plotgres keeps its tables in a [schema of its own](configuration.md#the-schema), `plotgres`, and touches nothing else. When it starts, the log says which database and schema it uses. A role that can only use this schema is safer: see [a PostgreSQL that you already have](installation.md#with-a-postgresql-you-already-have).

## Create the administrator

While there is no user, each start writes a token to the standard error output:

```text
Plotgres has no administrator yet. Open https://example.com/analytics and create one with this token:

    5dh3asVv-5r9_FjmfPoQwG2rup3wJHgiK-FkQ8L3dk4
```

Open the address and enter it. With a function `log` of your own, the token is in the field `setup_token` of one entry. [Getting started](getting-started.md) goes on from here.

## Start and stop

```js
const analytics = plotgres({ onError: () => process.exit(1) });
app.use(analytics);
await analytics.ready();

process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit();
});
```

- **`ready()`** waits until Plotgres can do its work. It fails if it cannot start, and says why. You do not have to call it: until then, the web app says that Plotgres is starting.
- **`close()`** ends it like the container does. Requests have 8 seconds to end, then queries are cancelled, and schedules, alerts and reports stop. New requests get the status 503. Call it before your process ends. Plotgres never listens for signals itself. Without `close()`, it also keeps the process running.
- **If Plotgres stops by itself**, for example because its database cannot be reached at the start, your application goes on. Requests for Plotgres get the status 503, the log says why, and `onError` is called. It does not start again by itself. To end the process is the simplest answer, if something starts it again.

**You can run several processes** with one database, for example with `cluster` or on several machines. Schedules, alerts and reports run only once.

## Update

Plotgres updates its tables when it starts, and there is no way back but a backup. So [make one](installation.md#back-up), stop **all** processes that use the database, install the new version in all of them, and start them. A deployment that replaces one process after the other lets two versions work on the same tables, which can show wrong results or lose what people save.

The packages all have the version of Plotgres, and an adapter works only with the same version of `@plotgres/core`.

## The address of the client

The limits on wrong passwords count by address, and the history shows it. Without a proxy in front of your application, there is nothing to do. Behind [a reverse proxy](reverse-proxy.md), every request seems to come from the proxy:

- **Name the proxy**, in `PLOTGRES_TRUSTED_PROXIES` or in your framework: `app.set("trust proxy", "10.0.0.5")` in Express and NestJS, or `app.proxy` with `app.maxIpsCount` in Koa. If the framework trusts everybody, as with `app.set("trust proxy", true)`, Plotgres does not follow it, because anyone could then write any address. Fastify does not say whom it trusts, so there only `PLOTGRES_TRUSTED_PROXIES` counts.
- **The proxy must pass on the whole path**, as [below a path](reverse-proxy.md#below-a-path) says.
- With `fetch`, say the address yourself, from the connection, or from a header that your own proxy always replaces. Without it, everybody shares one limit, so one attacker can keep all others from signing in. The log warns about this once.

## Serverless hosts

Hosts such as Vercel start a process with a request, stop it between two requests, and end it without a word. Several can run at once. **We expect Plotgres to work there, but have not tried it on Vercel itself.** We simulated such a host, on macOS and Linux: a process that stands still as soon as everything is answered, loses its connections in the meantime, is ended in the middle of a query, and starts four times at the same moment.

[The container](installation.md) is still the better choice if you can have one. Here, the first request to a new process takes 1.0 to 1.3 seconds, with one processor and tables that exist already, and each process needs about 300 MB.

What it needs:

- **Something that calls Plotgres**, or schedules, alerts and reports do not run. Set `dueWork: "route"`, see [due work](configuration.md#due-work). With `dueWork: "off"`, nobody can make any.
- **`waitUntil`**, so that the host lets an email leave before it stops the process. With Next.js, the package does this by itself. Usually this takes a second or two. An email server that hardly answers can take 45 seconds for one email, and if many people ask at once, their emails leave one after the other. Plotgres then asks the host to wait for as long as one leaves after the other, at most 5 minutes. So let the function run for at least a minute (`maxDuration` on Vercel). If the host ends it earlier, the emails that are left go with the next call.
- **Few connections.** Each process has its own. Set `PLOTGRES_DATABASE_CONNECTIONS` to 3 and add `pool_max_conn_idle_time=10s` to the address of the database. With many processes, put a pooler in front of the database. PgBouncer in transaction mode works, with prepared statements turned on (`max_prepared_statements`).
- **The administrator before anything else.** While there is none, each process that starts makes a new token, and only the newest works. Run your application on your own computer with the same database and key, and [create the administrator](#create-the-administrator) there.

What is different:

- **The limits count for each process.** Whoever guesses passwords gets as many attempts as there are processes. Limits for queries at the same time also count for each.
- An export or a query that takes longer than the host allows is cut off.
- Exports and large results are streams, which many hosts allow to be larger than other answers.

### Vercel

The route file for [Next.js](#nextjs), with the address of the client and the secret that Vercel sends:

```js
// app/analytics/[[...path]]/route.js
import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const maxDuration = 300;
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres({
  dueWork: "route",
  cronSecret: process.env.CRON_SECRET,
  cronSeconds: 280, // Less than maxDuration.
  // Vercel always replaces this header, so nobody can choose it.
  clientAddress: (request) => request.headers.get("x-forwarded-for") ?? undefined,
});
```

```json
{
  "crons": [{ "path": "/analytics/api/due-work", "schedule": "*/5 * * * *" }]
}
```

This is `vercel.json`. Set `CRON_SECRET` in the settings of the project, at least 16 characters. Plotgres never takes it from the environment by itself, because it can belong to something else.

**How often Vercel calls depends on your plan.** On Hobby, a cron job runs [at most once a day](https://vercel.com/docs/schedules/cron-jobs/usage-and-pricing), at any time within the hour, and a schedule for more makes the deployment fail. On Pro, it can be every minute. On Hobby, call the address from [somewhere else](configuration.md#due-work) if once a day is not enough. Vercel calls these cron jobs a legacy feature, and [Schedules](https://vercel.com/docs/schedules) their successor, which we have not looked at closely.

Without Next.js, give `waitUntil` of `@vercel/functions`: `plotgres({ waitUntil, ... })`.

The files of Plotgres are 12 MB of the 250 MB that a function can have. Next.js finds them by itself.

## Security

**Read first what [sharing a host](security.md#other-applications-on-the-same-host) means.** A script in your application can act as whoever is signed in to Plotgres. If that is too much, give Plotgres a host name of its own and pass only its requests on to it.

Here, Plotgres also shares the process:

- **Whoever can change your application, or one of its packages, can read everything in Plotgres**: the encryption key, the passwords of the databases, all results. The container keeps these apart.
- A mistake in your application that lets someone run code gives them the same.
- Both use the same memory and file descriptors. If your application takes all of them, Plotgres stops too.

Everything else is as in [security](security.md). Plotgres checks every address that it connects to in the same way, opens no port, and never sees requests outside of its path.

## Limits

- On hosts that stop between requests, schedules need [something that calls Plotgres](#serverless-hosts). The edge runtimes of Vercel and Cloudflare cannot run it at all.
- Plotgres uses one processor. A large export makes others in Plotgres wait, but not your application.
- On Windows, `PLOTGRES_SECRETS_DIRECTORY` does not work: the server takes a path that begins with a letter and a colon for an incomplete one.
- Commands such as [`plotgres password-link`](sign-in.md#if-no-administrator-can-sign-in) and `plotgres export` are not in the packages. Run them with the [container or the program](installation.md#without-docker) of the same version and the same settings.
- **Bun 1.5** ran the setup, a connection, queries and the end in a short try. **Deno 2.9** did too, but did not end cleanly. We test only Node.

## Build and install the packages

You need Docker, and a copy of the [repository](https://github.com/Sealos/plotgres):

```sh
make packages VERSION=v0.7.0
mkdir -p ~/plotgres-packages
for name in core express; do npm pack --pack-destination ~/plotgres-packages ./bin/packages/$name; done
```

Then, in the folder of your application:

```sh
npm install ~/plotgres-packages/plotgres-core-0.7.0.tgz ~/plotgres-packages/plotgres-express-0.7.0.tgz
```

Always install `core` together with the package of your framework, from the same build.

The packages have the [licence of Plotgres](../LICENSE). `THIRD-PARTY-LICENSES.txt` in `@plotgres/core` has those of the software inside.
