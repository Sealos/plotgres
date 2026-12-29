import { check, path } from "./check.ts";

const cwd = `${import.meta.dirname}/large/next`;
// Its folders are the path, so it needs that of this application.
if (path !== "/analytics") {
  throw new Error("Test Next.js with TEST_PATH=/analytics");
}
// Next.js ends without telling anybody, so PostgreSQL ends the queries when the connections are gone.
check({ name: "Next.js", command: ["node_modules/next/dist/bin/next", "start"], cwd, hasNoAddress: true, isNotClosed: true });
