// Express 5, or 4 with EXPRESS=express4. Plotgres comes before what would read or change its requests.
import { plotgres } from "@plotgres/express";
import compression from "compression";
import helmet from "helmet";

const { default: express } = await import(process.env.EXPRESS ?? "express");
const app = express();
const analytics = plotgres();
if (process.env.PROXY !== undefined) {
  app.set("trust proxy", process.env.PROXY === "true" ? true : process.env.PROXY);
}
app.use(process.env.MOUNT ?? "/", analytics); // It finds its path by itself.
app.use(helmet(), compression(), express.json());
app.post("/echo", (request, response) => response.json(request.body));
app.use((request, response) => response.status(404).send("not here"));

const server = app.listen(Number(process.env.PORT), "127.0.0.1");
process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit(0);
});
