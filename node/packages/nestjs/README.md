# @plotgres/nestjs

[Plotgres](https://github.com/Sealos/plotgres), a small BI tool for PostgreSQL, as a part of your application with NestJS, on Express. It is the whole of Plotgres, without a container: the package brings the program for your system and starts it beside your application.

```ts
import { Module } from "@nestjs/common";
import { PlotgresModule } from "@plotgres/nestjs";

@Module({ imports: [PlotgresModule.forRoot()] })
export class AppModule {}
```

The settings are options of the function, or variables of the environment: `PLOTGRES_DATABASE_URL`, `PLOTGRES_ENCRYPTION_KEY` and `PLOTGRES_PUBLIC_URL` are required.

Read [the guide](https://plotgres.com/node/) first. It says when the container is better, how to create the administrator, and what it means for security that Plotgres shares your application and your host.

If something does not work, `DEBUG=plotgres` shows what it does.

Plotgres is source-available under the Apache License 2.0 with the Commons Clause.
