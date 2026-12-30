import "reflect-metadata";

import { Body, Controller, Module, Post } from "@nestjs/common";
import { NestFactory } from "@nestjs/core";
import { PlotgresModule } from "@plotgres/nestjs";

@Controller()
class Echo {
  @Post("echo")
  echo(@Body() body: object): object {
    return body;
  }
}

@Module({
  imports: [
    process.env.ASYNC === undefined
      ? PlotgresModule.forRoot()
      : PlotgresModule.forRootAsync({ useFactory: async () => ({ databaseUrl: process.env.PLOTGRES_DATABASE_URL }) }),
  ],
  controllers: [Echo],
})
class Application {}

const app = await NestFactory.create(Application);
app.enableShutdownHooks(); // So that Plotgres also closes when the process gets a signal.
await app.listen(Number(process.env.PORT), "127.0.0.1");
