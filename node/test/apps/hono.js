import { serve } from "@hono/node-server";
import { plotgres } from "@plotgres/hono";
import { Hono } from "hono";
import { compress } from "hono/compress";

const app = new Hono();
const analytics = plotgres();
app.use(analytics);
app.use(compress());
app.post("/echo", async (context) => context.json(await context.req.json()));
app.notFound((context) => context.text("not here", 404));
const server = serve({ fetch: app.fetch, port: Number(process.env.PORT), hostname: "127.0.0.1" });
process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit(0);
});
