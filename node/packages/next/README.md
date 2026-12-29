# @plotgres/next

[Plotgres](https://github.com/Sealos/plotgres), a small BI tool for PostgreSQL, as a part of your application with Next.js, app router. It is the whole of Plotgres in a thread of your process, without a container.

```js
// app/analytics/[[...path]]/route.js
import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres();

// next.config.js
export default { serverExternalPackages: ["@plotgres/core"], skipTrailingSlashRedirect: true };
```

The settings are options of the function, or variables of the environment: `PLOTGRES_DATABASE_URL`, `PLOTGRES_ENCRYPTION_KEY` and `PLOTGRES_PUBLIC_URL` are required.

Read [the guide](https://sealos.github.io/plotgres/docs/node/) first. It says when the container is better, how to create the administrator, and what it means for security that Plotgres shares your process and your host.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
