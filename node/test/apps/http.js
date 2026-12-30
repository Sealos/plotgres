// No framework, and settings at the init. The rest of the application is in the function at the end.
import { createServer } from "node:http";

import { plotgres } from "@plotgres/core";

const analytics = plotgres({
  databaseUrl: process.env.PLOTGRES_DATABASE_URL,
  publicUrl: process.env.PLOTGRES_PUBLIC_URL,
  encryptionKey: undefined,
});
const server = createServer((request, response) => {
  if (request.url === "/echo") {
    request.pipe(response);
    return;
  }
  analytics(request, response, () => {
    response.writeHead(404).end("not here");
  });
});
server.listen(Number(process.env.PORT), "127.0.0.1");
process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit(0);
});
