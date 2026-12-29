import { plotgres } from "@plotgres/fastify";
import Fastify from "fastify";

const app = Fastify({ trustProxy: process.env.PROXY === "true" });
app.register(plotgres, {}); // Closes with the application.
app.post("/echo", (request, reply) => reply.type("application/json").send(JSON.stringify(request.body)));
app.setNotFoundHandler((request, reply) => reply.code(404).send("not here"));
await app.listen({ port: Number(process.env.PORT), host: "127.0.0.1" });
process.on("SIGTERM", () => app.close());
