# @plotgres/core

[Plotgres](https://plotgres.com) is a small, self-hosted BI tool for PostgreSQL, and this package runs it inside your Node.js application, below a path such as `/analytics`.

```sh
npm install @plotgres/core
```

For `node:http`, Connect and frameworks without a package of their own:

```js
import { createServer } from "node:http";
import { plotgres } from "@plotgres/core";

createServer(plotgres()).listen(3000);
```

Set these env variables before you start your application:

```sh
PLOTGRES_DATABASE_URL=postgres://user:password@localhost:5432/database
PLOTGRES_ENCRYPTION_KEY="<output of: openssl rand -base64 32>"
PLOTGRES_PUBLIC_URL=http://localhost:3000/analytics
```

Then open `http://localhost:3000/analytics`. Your application prints the token for creating the first administrator.

There are packages for [Express](https://www.npmjs.com/package/@plotgres/express), [Fastify](https://www.npmjs.com/package/@plotgres/fastify), [Koa](https://www.npmjs.com/package/@plotgres/koa), [Hono](https://www.npmjs.com/package/@plotgres/hono), [NestJS](https://www.npmjs.com/package/@plotgres/nestjs) and [Next.js](https://www.npmjs.com/package/@plotgres/next). They need this one too.

You need Node.js 22 or later and PostgreSQL 14 or later. Read [the guide](https://plotgres.com/node/) before you deploy. It covers all options, security, reverse proxies, serverless hosts and updates.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
