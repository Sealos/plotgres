# @plotgres/fastify

[Plotgres](https://github.com/Sealos/plotgres), a small BI tool for PostgreSQL, as a part of your application with Fastify. It is the whole of Plotgres in a thread of your process, without a container.

```js
import { plotgres } from "@plotgres/fastify";
import Fastify from "fastify";

const app = Fastify();
app.register(plotgres, {}); // Closes with the application.
await app.listen({ port: 3000 });
```

The settings are options of the function, or variables of the environment: `PLOTGRES_DATABASE_URL`, `PLOTGRES_ENCRYPTION_KEY` and `PLOTGRES_PUBLIC_URL` are required.

Read [the guide](https://sealos.github.io/plotgres/docs/node/) first. It says when the container is better, how to create the administrator, and what it means for security that Plotgres shares your process and your host.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
