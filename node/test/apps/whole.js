// For whole.test.ts, which says with messages what it should do.
import { createServer } from "node:http";

import { plotgres } from "@plotgres/core";

const analytics = plotgres({ onError: (error) => process.send({ error: error.message }) });
const server = createServer(analytics);
server.listen(Number(process.env.PORT), "127.0.0.1");
analytics.ready().then(
  () => process.send({ ready: true }),
  () => undefined,
);
process.on("message", async ({ close }) => {
  if (close) {
    const start = performance.now();
    await analytics.close();
    process.send({ closed: performance.now() - start });
  }
});
process.on("SIGTERM", async () => {
  server.close();
  await analytics.close();
  process.exit(0);
});
