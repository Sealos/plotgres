# @plotgres/fastify

[Plotgres](https://plotgres.com) is a small, self-hosted BI tool for PostgreSQL, and this package runs it inside your Fastify application, below a path such as `/analytics`.

```sh
npm install @plotgres/core @plotgres/fastify
```

```js
import { plotgres } from "@plotgres/fastify";
import Fastify from "fastify";

const app = Fastify();
app.register(plotgres, {}); // Closes with the application.
await app.listen({ port: 3000 });
```

Set these env variables before you start your application:

```sh
PLOTGRES_DATABASE_URL=postgres://user:password@localhost:5432/database
PLOTGRES_ENCRYPTION_KEY="<output of: openssl rand -base64 32>"
PLOTGRES_PUBLIC_URL=http://localhost:3000/analytics
```

Then open `http://localhost:3000/analytics`. Your application prints the token for creating the first administrator.

You need Node.js 22 or later and PostgreSQL 14 or later. Read [the guide](https://plotgres.com/node/) before you deploy. It covers all options, security, reverse proxies, serverless hosts and updates.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
