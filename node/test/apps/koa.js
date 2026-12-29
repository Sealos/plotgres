import { plotgres } from "@plotgres/koa";
import Koa from "koa";

const app = new Koa();
const analytics = plotgres();
app.use(analytics);
app.use((context) => {
  if (context.path === "/echo") {
    context.type = "json";
    context.body = context.req;
  } else {
    context.status = 404;
    context.body = "not here";
  }
});
const server = app.listen(Number(process.env.PORT), "127.0.0.1");
process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit(0);
});
