# In a Node.js application

<!--
title: Run Plotgres inside a Node.js application
description: Mount Plotgres in your Express, Fastify, Koa, Hono, NestJS or Next.js application, below a path such as /analytics, with PostgreSQL and no container.
-->

You can mount Plotgres in your Node.js application, for example at `https://example.com/analytics`. The npm packages contain the complete server and web app, so you don't need a container. You need Node.js 22 or later and a PostgreSQL database, version 14 or later, which can be the one your application already uses.

```sh
npm install @plotgres/core@next @plotgres/express@next
```

The tag `next` installs the current beta. You need it until version 0.8.0 is out, because the packages without it are only placeholders.

```js
import express from "express";
import { plotgres } from "@plotgres/express";

const app = express();
app.use(plotgres({
  databaseUrl: process.env.PLOTGRES_DATABASE_URL,
  encryptionKey: process.env.PLOTGRES_ENCRYPTION_KEY,
  publicUrl: "http://localhost:3000/analytics",
}));
app.listen(3000);
```

Set the [two env variables](#required-settings), start the application, open `http://localhost:3000/analytics` and [create the administrator](#create-the-administrator).

## Your framework

Install `@plotgres/core` and the package for your framework in the same version. They all take [the same options](#options). The examples below pass none, so Plotgres reads its settings from env variables.

| Framework | Package |
|---|---|
| Express 4.22 or later, and 5 | `@plotgres/express` |
| Fastify 5 | `@plotgres/fastify` |
| Koa 3 | `@plotgres/koa` |
| Hono 5 | `@plotgres/hono` |
| NestJS 12, on Express | `@plotgres/nestjs` |
| Next.js 16, App Router | `@plotgres/next` |
| `node:http` and [others](#other-frameworks) | `@plotgres/core` alone |

Plotgres reads its path from `publicUrl`, handles the requests under that path, and passes all others on to your application. Don't repeat the path, as in `app.use("/analytics", plotgres())`. In Express this works if the path matches `publicUrl`, but AI applications then can't [sign in to the MCP server](reverse-proxy.md#applications-in-the-cloud), because that needs two addresses at the root of the host.

**Add Plotgres before body parsers, helmet and compression.** It sets its own security headers, compresses its responses and reads request bodies with its own limits. If a body parser has already read the body of a request, Plotgres reconstructs it when it can do so exactly. Otherwise it returns a 500 that explains the problem. The packages for Fastify and NestJS handle the order for you.

### Express

```js
import express from "express";
import { plotgres } from "@plotgres/express";

const app = express();
app.use(plotgres()); // Before body parsers, helmet and compression.
app.use(express.json());
app.listen(3000);
```

### Fastify

```js
import { plotgres } from "@plotgres/fastify";
import Fastify from "fastify";

const app = Fastify();
app.register(plotgres, {});
await app.listen({ port: 3000 });
```

Plotgres closes when you call `app.close()`.

### Koa

```js
import { plotgres } from "@plotgres/koa";
import Koa from "koa";

const app = new Koa();
app.use(plotgres()); // Before body parsers.
app.listen(3000);
```

### Hono

This uses `@hono/node-server`:

```js
import { serve } from "@hono/node-server";
import { plotgres } from "@plotgres/hono";
import { Hono } from "hono";

const app = new Hono();
app.use(plotgres()); // Before compress().
serve({ fetch: app.fetch, port: 3000 });
```

### NestJS

```ts
import { Module } from "@nestjs/common";
import { PlotgresModule } from "@plotgres/nestjs";

@Module({ imports: [PlotgresModule.forRoot()] })
export class AppModule {}
```

To take the options from other modules, such as a `ConfigService`, use `PlotgresModule.forRootAsync({ imports, inject, useFactory })`.

NestJS waits at startup until Plotgres is ready, and closes it with the application. Call `app.enableShutdownHooks()` so that this also happens on signals such as `SIGTERM`. If your NestJS application runs on Fastify, register `@plotgres/fastify` in `main.ts` instead.

### Next.js

Save this as `app/analytics/[[...path]]/route.js`. The folder has to match the path of `publicUrl`:

```js
import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres();
```

Keep Next.js from bundling Plotgres, or the build fails with `Can't resolve '../server/...'`:

```js
// next.config.js
export default {
  serverExternalPackages: ["@plotgres/core"],
  skipTrailingSlashRedirect: true, // Plotgres has the address /analytics/, and Next.js would redirect it.
};
```

Next.js doesn't expose the client's IP address. Pass the option `clientAddress`, a function that gets the request and returns the address, as in the [example for Vercel](#vercel). [The address of the client](#the-address-of-the-client) explains which headers you can trust.

Plotgres starts with the first request, so `next build` needs neither a database nor the settings. When Next.js exits, it doesn't close Plotgres, so running queries are cut off.

`@plotgres/next` works with `next start` and with `output: "standalone"`, which also copies the native program. Build the standalone output on the system where it will run. The Edge runtime isn't supported.

If AI applications [sign in to the MCP server](reverse-proxy.md#applications-in-the-cloud), add a second file, `app/.well-known/[...path]/route.js`, that re-exports `GET` from `app/analytics/[[...path]]/route.js` and has the same `dynamic` line.

### Other frameworks

`plotgres` from `@plotgres/core` returns a handler that you can call in two ways:

- `analytics(request, response, next)` takes Node.js request and response objects. This is enough for `createServer(plotgres())` and for Connect.
- `analytics.fetch(request, { clientAddress })` takes a web standard `Request` and returns a `Response`.

`analytics.owns(pathname)` tells you whether a path belongs to Plotgres. These examples for hapi, h3 and Elysia have been tried by hand, but aren't part of our automated tests:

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

Elysia doesn't provide the client's address, so all its clients share one [sign-in limit](#the-address-of-the-client).

Nuxt, SvelteKit, Astro, React Router and AdonisJS should work too, but we haven't tried them. For SvelteKit, this would go into `src/hooks.server.js`:

```js
export const handle = ({ event, resolve }) => (analytics.owns(event.url.pathname)
  ? analytics.fetch(event.request, { clientAddress: event.getClientAddress() })
  : resolve(event));
```

Nuxt uses h3, an Astro endpoint has `request` and `clientAddress`, and a resource route in React Router has `request`.

If you use a bundler or a development server, exclude `@plotgres/core` from the bundle:

| Tool | Setting |
|---|---|
| Next.js | `serverExternalPackages: ["@plotgres/core"]` |
| Vite, SvelteKit, Astro | `ssr: { external: ["@plotgres/core"] }` |
| Nuxt, Nitro | `nitro: { externals: { external: ["@plotgres/core"] } }` |
| esbuild, webpack, Rollup | `external` or `externals` |

Hot reloading doesn't start a second Plotgres. Each process runs one per database and schema, and replaces it only if the settings have changed.

## Required settings

Plotgres needs three settings, as options or as env variables:

```sh
PLOTGRES_DATABASE_URL=postgres://user:password@localhost:5432/database
PLOTGRES_ENCRYPTION_KEY="<output of: openssl rand -base64 32>"
PLOTGRES_PUBLIC_URL=http://localhost:3000/analytics
```

`PLOTGRES_DATABASE_URL` is the database where Plotgres stores its own data, such as users, questions and dashboards. You can use your application's database, because Plotgres keeps its tables in [a separate schema](configuration.md#the-schema), `plotgres`. A role that can only use this schema is safer than your application's own role: see [With a PostgreSQL you already have](installation.md#with-a-postgresql-you-already-have). You add the databases that you want to query later, in the app.

`PLOTGRES_ENCRYPTION_KEY` encrypts the passwords of those databases and other secrets. Create it once, use the same key in every process, and keep a copy in a safe place. Without it, a backup of the database can't be fully restored.

`PLOTGRES_PUBLIC_URL` is the address that people open, including the path. In production, use the `https://` address.

Plotgres doesn't use your application's `DATABASE_URL`, and it doesn't load `.env` files. If your application doesn't load them either, start it with `node --env-file=.env app.js`.

### Create the administrator

As long as there are no users, Plotgres prints a new token to stderr each time it starts:

```text
Plotgres has no administrator yet. Open https://example.com/analytics and create one with this token:

    5dh3asVv-5r9_FjmfPoQwG2rup3wJHgiK-FkQ8L3dk4

It is valid until it is used, or until the next start.
```

Open the address and enter the token. If you pass your own `log` function, the token is in the field `setup_token` of a log entry instead. [Getting started](getting-started.md) continues from here.

<a id="security"></a>

## Protect the path

Plotgres has its own users and sign-in, and doesn't know who is signed in to your application. You don't have to protect the path yourself, but you can put your own authentication middleware in front of it. In Express, add it before Plotgres:

```js
app.use("/analytics", requireEmployee); // Your own middleware.
app.use(plotgres());
```

People then sign in to your application first, and to Plotgres after that. If your application uses single sign-on, connect Plotgres to the same [provider](sign-in.md), so that nobody needs a second password.

Your middleware also blocks requests that don't come from a signed-in employee: [public links](sharing.md), [embedded dashboards](embedding.md), the [API and the MCP server](public-api.md), and the [route for due work](#serverless-hosts). If you use any of these, let their paths through or leave out the middleware. It must not read the request body.

### What your application can access

**Anyone who can change your application or one of its npm packages can read everything in Plotgres**, including the encryption key, the database passwords and all results. The same is true for an attacker who can run code in your application. A container keeps the two apart.

In the browser, a script on any page of your application can act as the person who is signed in to Plotgres, because both have the same origin. An XSS vulnerability in your application is therefore also one in Plotgres. If that is too risky, [give Plotgres its own host name](security.md#other-applications-on-the-same-host).

Other users on the same machine can't connect to Plotgres. The native program opens no port or socket, accepts requests only from your process, and gets its settings through a pipe, so they don't appear in its arguments or its environment. Everything else in [Security](security.md) applies here too.

### The address of the client

Plotgres limits failed sign-ins per client IP address and shows the address in the history. Without a reverse proxy, you don't have to set anything, except in Next.js and other frameworks where you call `fetch`.

Behind [a reverse proxy](reverse-proxy.md), all requests seem to come from the proxy until you mark it as trusted, in `PLOTGRES_TRUSTED_PROXIES` or in your framework:

- Express and NestJS: `app.set("trust proxy", "10.0.0.5")`. Plotgres ignores `true`, because clients could then fake their address.
- Koa: `app.proxy` together with `app.maxIpsCount`.
- Fastify: only `PLOTGRES_TRUSTED_PROXIES` works, because Fastify doesn't tell plugins which proxies it trusts.
- Hono: `PLOTGRES_TRUSTED_PROXIES`, or the option `clientAddress`, a function that gets the context.

With `fetch` and in Next.js, pass `clientAddress` yourself. Take it from the connection, or from a header that your proxy always overwrites. Without an address, all clients share one limit, so a single attacker can lock everyone out. The log warns about this once.

The proxy has to forward the full path, as described in [Below a path](reverse-proxy.md#below-a-path).

## Options

You can set everything in code or with env variables. Options in code take precedence, and `undefined` counts as not set.

| Option | Env variable | Meaning |
|---|---|---|
| `databaseUrl` | `PLOTGRES_DATABASE_URL` | Required. Database where Plotgres keeps its own data |
| `encryptionKey` | `PLOTGRES_ENCRYPTION_KEY` | Required. 32 bytes in base64, from `openssl rand -base64 32` |
| `publicUrl` | `PLOTGRES_PUBLIC_URL` | Required. Address where people open Plotgres, including the path |
| `memoryLimitMegabytes` | `PLOTGRES_MEMORY_LIMIT_MEGABYTES` | Memory that the server tries to stay below, from 50 to 4000. This is a soft limit for the server alone. WebAssembly needs about 230 MB on top of it for Node.js and the compiled code. No limit by default |
| `runAs` | `PLOTGRES_RUN_AS` | `auto` (default), `program` or `webassembly`. See [how it runs](#how-it-runs) |
| `settings` | their own names | All other [settings of Plotgres](configuration.md#all-settings), for example `settings: { PLOTGRES_SMTP_HOST: "smtp.example.com" }` |
| `dueWork` | `PLOTGRES_DUE_WORK` | How schedules, alerts and reports run: `background` (default) runs them in Plotgres, `route` only when an external caller such as cron asks for it, and `off` never, so nobody can create any. See [due work](configuration.md#due-work) |
| `cronSecret` | `PLOTGRES_CRON_SECRET` | Secret that the caller of the route sends, at least 16 characters. Required with `route` |
| `cronSeconds` | `PLOTGRES_CRON_SECONDS` | How many seconds one call to the route can take, from 15 to 3600. The default is 50 |
| `waitUntil` | | For [serverless hosts](#serverless-hosts): a function that gets a promise for work that continues after a response |
| `log` | | Function that gets each log entry as an object. By default, the log goes to stderr |
| `onError` | | Function that gets the error if Plotgres can't start or stops unexpectedly |
| `clientAddress` | | Only for `@plotgres/hono` and `@plotgres/next`: function that returns [the address of the client](#the-address-of-the-client) |

A few things about env variables and certificates:

- `PLOTGRES_DATABASE_URL_FILE` is the path of a file that contains the database URL.
- `PLOTGRES_LISTEN_ADDRESS` is ignored, because your application does the listening.
- If you set a value or its `_FILE` variant in code, Plotgres ignores both in the environment.
- Apart from [`DEBUG`](#logs-and-debug) and the certificate settings of Node.js, Plotgres reads only variables that begin with `PLOTGRES_`. It ignores `PGPASSWORD`, for example.
- For TLS, Plotgres trusts the CAs of Node.js and those of the operating system. Add your own with `NODE_EXTRA_CA_CERTS`. Before Node.js 22.15, the CAs of the operating system aren't included.

## Start and stop

Plotgres starts when you call `plotgres()`, or with the first request in Next.js. You can wait for it, and you should close it before your process exits:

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

`ready()` resolves when Plotgres can answer requests, and rejects with the reason if it can't start. Calling it is optional: requests that arrive during startup wait for up to 10 seconds, and after that get a response saying that Plotgres is starting.

`close()` gives running requests 8 seconds to finish, then cancels their queries and stops the background work. New requests get a 503. Plotgres doesn't handle signals itself, and an open instance keeps the Node.js process alive. If your process exits without `close()`, Plotgres exits too, but running requests and queries are cut off.

`plotgres()` throws if a required setting is missing or an option is invalid, so you notice it at the first start. If Plotgres fails later, for example because it can't reach its database, your application keeps running. Requests to Plotgres get a 503, the log has the reason, and `onError` is called. Plotgres doesn't restart itself. If a process manager restarts your application, exit in `onError` as above.

NestJS is different: it waits for Plotgres at startup, so your application doesn't start if Plotgres can't.

You can run several processes with the same database, with `cluster` or on several machines. Schedules, alerts and reports still run only once. Each process has its own Plotgres, with its own memory and its own [database connections](configuration.md#connections-to-the-database-of-plotgres).

## How it runs

On the systems below, Plotgres runs as a native program, which `@plotgres/core` starts as a child process. It exits with your application, even after a crash.

| System | CPU |
|---|---|
| Linux, including Alpine | x64, arm64 |
| macOS | Apple silicon, Intel |
| Windows | x64, arm64 (untested) |

If the program isn't available or can't be started, Plotgres runs as WebAssembly in a worker thread of your process. It has the same features, but is [slower and needs more memory](#size-and-speed).

At startup, the log says which one is used, in the field `runs_as`. For WebAssembly, `reason` says why. Common causes are:

- The package with the program is missing. Each system has its own, such as `@plotgres/linux-x64`, which is an optional dependency of `@plotgres/core`. It's missing if you installed with `--omit=optional`, or copied `node_modules` from another system, such as from a Mac into a Linux image. Run `npm install` on the system where the application runs, for example in the `Dockerfile`.
- The host doesn't allow child processes, or doesn't allow running files from `node_modules`.
- The file lost its executable permission when it was copied. The reason then contains `EACCES`.

With `runAs: "program"`, Plotgres fails to start instead of falling back to WebAssembly. With `runAs: "webassembly"`, it never starts a child process.

If the program starts and then fails, for example because of an invalid setting or an unreachable database, there is no fallback, because WebAssembly would fail too.

The packages have no install scripts and download nothing at runtime. `node_modules` can be read-only.

## Serverless hosts

On hosts such as Vercel, a process starts with a request, is paused between requests and can be killed at any time. Plotgres is built to handle this, and we tested it in a simulation of such a host, but not on Vercel itself. If you can run [the container](installation.md) or a normal Node.js process, prefer that.

1. Set `dueWork: "route"` and a `cronSecret`, and have something call `/analytics/api/due-work` regularly. Otherwise schedules, alerts and reports don't run. [Due work](configuration.md#due-work) describes the route and has an example with cron.
2. Pass `waitUntil`, so that the host doesn't pause the process before an email is sent. `@plotgres/next` does this for you.
3. Allow at least 60 seconds per function call. Sending an email usually takes a second or two, but up to 45 seconds with a slow SMTP server. If many emails are waiting, Plotgres asks the host for up to 5 minutes. Emails that don't get sent in time go out with the next call of the route.
4. Limit the database connections, because each process has its own. Set `PLOTGRES_DATABASE_CONNECTIONS` to 3 and add `pool_max_conn_idle_time=10s` to the database URL. With many processes, use a connection pooler. PgBouncer works in transaction mode if `max_prepared_statements` is set.
5. [Create the administrator](#create-the-administrator) before you deploy, by running your application on your own machine with the same database and encryption key. On the host, each new process replaces the token of the one before.

Limits for failed sign-ins and for simultaneous queries apply per process, so an attacker who guesses passwords gets more attempts when more processes run. Queries and exports that take longer than the host allows are cut off. Exports and large results are streamed, and many hosts allow streamed responses to be larger than others.

With one CPU and an existing database, the first request to a new process took 0.1 to 0.2 seconds with the native program and 1.0 to 1.2 seconds with WebAssembly. At startup, a process needs about 105 MB of memory with the native program and 275 MB with WebAssembly. Your host may not allow the native program, so check [which one runs](#how-it-runs).

### Vercel

This is the route file for [Next.js](#nextjs) with the client's address and the secret that Vercel sends:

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

Add the cron job to `vercel.json`:

```json
{
  "crons": [{ "path": "/analytics/api/due-work", "schedule": "*/5 * * * *" }]
}
```

Set `CRON_SECRET` in the project settings, with at least 16 characters. Plotgres doesn't read this variable by itself, so pass it as above.

On the Hobby plan, a cron job can run only [once a day](https://vercel.com/docs/schedules/cron-jobs/usage-and-pricing), at any time within the hour, and a deployment with a more frequent schedule fails. If you need more, call the route from [somewhere else](configuration.md#due-work). On Pro, cron jobs can run every minute. Vercel now calls cron jobs a legacy feature and [Schedules](https://vercel.com/docs/schedules) their successor, which we haven't tried.

Without Next.js, pass `waitUntil` from `@vercel/functions`: `plotgres({ waitUntil, ... })`.

Plotgres takes up about 44 MB of the 250 MB that a function can have.

## Logs and DEBUG

Plotgres writes its log to stderr, with one JSON object per line. `PLOTGRES_LOG_LEVEL` sets the level: `debug`, `info` (default), `warn` or `error`. The log contains no passwords, cookies or keys, except for the token for the first administrator.

If something doesn't work, start your application with `DEBUG=plotgres`. The log then also shows the path that Plotgres answers, the requests that your application passes to it, and what the server does in the background.

`DEBUG` works as in the npm package [debug](https://www.npmjs.com/package/debug), including lists and patterns such as `DEBUG=express:*,plotgres` and `*,-plotgres`. It has the same effect as `PLOTGRES_LOG_LEVEL=debug`, and is ignored if you set a log level.

To send the log to your own logger, pass a `log` function. This example uses the package `debug`:

```js
import createDebug from "debug";

const debug = createDebug("plotgres");
app.use(plotgres({ log: (line) => debug("%o", line) }));
```

In this example, you see nothing unless `DEBUG` includes `plotgres`, not even errors or the token for the administrator.

## Update

Plotgres updates its tables when a new version starts. To go back to the old version, you need a backup.

1. [Make a backup](installation.md#back-up).
2. Stop all processes that use the database. In a rolling deployment, two versions would work on the same tables, which can show wrong results or lose changes.
3. Install the new version of `@plotgres/core` and the package for your framework, then start the processes again.

## When to use the container

[The container](installation.md) runs the same server, separate from your application. It's the better choice if:

- people who can change your application shouldn't have access to [the data in Plotgres](#what-your-application-can-access)
- you deploy often, because each restart of your application also restarts Plotgres and cancels running queries
- many people use Plotgres at the same time, because the container handles about 40% more queries per second
- you run many processes of your application on one machine, because each has its own Plotgres
- you want to update Plotgres or limit its CPU and memory separately.

## Limits

- The Edge runtime of Vercel and Cloudflare Workers can't run Plotgres.
- The packages don't include commands such as [`plotgres password-link`](sign-in.md#if-no-administrator-can-sign-in) and `plotgres export`. Run them with the [container or the binary](installation.md#without-docker) in the same version and with the same settings.
- If your application drops privileges with `process.setuid`, call `plotgres()` afterwards. Otherwise the native program keeps the original privileges.
- WebAssembly uses one CPU core. A large export can slow down Plotgres for other people, but doesn't block your application. WebAssembly shares memory and file descriptors with your process, so if your application uses them up, Plotgres stops too.
- With WebAssembly on Windows, `PLOTGRES_SECRETS_DIRECTORY` doesn't work.
- Only Node.js is supported. In a short trial, Plotgres ran as WebAssembly on Bun 1.5 and Deno 2.9, but Deno didn't exit cleanly.

## Size and speed

`@plotgres/core` is an 11 MB download, and the native program adds 12 to 14 MB. Together they need 41 to 44 MB on disk.

These are medians of 7 runs with Express in a Linux container on an Apple M-series CPU. Other programs were running on the machine, so use the numbers only to compare the columns:

| | Native program | WebAssembly | Standalone binary |
|---|---|---|---|
| Memory after startup | 74 MB for the application and 37 MB for Plotgres | 269 MB in total | 36 MB |
| Memory after 8 seconds of queries | 186 MB and 63 MB | 380 MB in total | 63 MB |
| Ready after | 0.5 s | 0.9 s | 0.4 s |
| Query with 4 rows | 3.7 ms | 5.6 ms | 3.2 ms |
| Query with 2,000 rows | 5.9 ms | 11 ms | 5.6 ms |
| Query with 50,000 rows | 49 ms | 123 ms | 67 ms |
| Queries per second, 6 at a time | 990 | 510 | 1,390 |

An Express application without Plotgres uses about 60 MB. Under load, Node.js holds on to more memory for a while, because all responses pass through it.

The packages are under the [licence of Plotgres](../LICENSE). `THIRD-PARTY-LICENSES.txt` in `@plotgres/core` and in the packages with the native program lists the licences of the software inside.
