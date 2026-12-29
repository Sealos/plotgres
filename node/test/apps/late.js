// The same in the wrong order: other middleware has read the body, and changes headers and answers.
import { plotgres } from "@plotgres/express";
import compression from "compression";
import express from "express";
import helmet from "helmet";

const app = express();
const analytics = plotgres();
app.use(helmet(), compression(), express.json({ limit: "10mb" }), express.urlencoded(), analytics);
app.post("/echo", (request, response) => response.json(request.body));
app.use((request, response) => response.status(404).send("not here"));
app.listen(Number(process.env.PORT), "127.0.0.1");
process.on("SIGTERM", () => analytics.close().then(() => process.exit(0)));
