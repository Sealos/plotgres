# @plotgres/next

[Plotgres](https://plotgres.com) is a small, self-hosted BI tool for PostgreSQL, and this package runs it inside your Next.js (App Router) application, below a path such as `/analytics`.

```sh
npm install @plotgres/core @plotgres/next
```

```js
// app/analytics/[[...path]]/route.js
import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres();
```

```js
// next.config.js
export default { serverExternalPackages: ["@plotgres/core"], skipTrailingSlashRedirect: true };
```

Set these env variables before you start your application:

```sh
PLOTGRES_DATABASE_URL=postgres://user:password@localhost:5432/database
PLOTGRES_ENCRYPTION_KEY="<output of: openssl rand -base64 32>"
PLOTGRES_PUBLIC_URL=http://localhost:3000/analytics
```

Then open `http://localhost:3000/analytics`. Your application prints the token for creating the first administrator.

Next.js doesn't pass on the client's address, which Plotgres needs to limit failed sign-ins. The guide explains how to set `clientAddress`.

You need Node.js 22 or later and PostgreSQL 14 or later. Read [the guide](https://plotgres.com/node/) before you deploy. It covers all options, security, reverse proxies, serverless hosts and updates.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
