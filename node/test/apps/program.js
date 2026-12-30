// For program.test.ts, which says with messages how the application should end.
import { createServer } from "node:http";

import { plotgres } from "@plotgres/core";

const analytics = plotgres({ onError: (error) => process.send?.({ error: error.message }) });
createServer(analytics).listen(Number(process.env.PORT), "127.0.0.1");
process.on("message", ({ end }) => {
  if (end === "exit") {
    process.exit(3);
  } else if (end === "crash") {
    throw new Error("a mistake in the application");
  } else if (end === "abort") {
    process.abort();
  }
});
if (process.env.HANDLES_SIGNALS === "true") {
  for (const signal of ["SIGINT", "SIGTERM"]) {
    process.on(signal, async () => {
      await analytics.close();
      process.exit(0);
    });
  }
}
