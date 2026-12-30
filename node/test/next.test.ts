import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { check, path } from "./check.ts";

const cwd = `${import.meta.dirname}/large/next`;
// Its folders are the path, so it needs that of this application.
if (path !== "/analytics") {
  throw new Error("Test Next.js with TEST_PATH=/analytics");
}
// Next.js ends without telling anybody, so PostgreSQL ends the queries when the connections are gone.
check({
  name: "Next.js",
  command: ["node_modules/next/dist/bin/next", "start"],
  cwd,
  hasNoAddress: true,
  isNotClosed: true,
});

test("Next.js finds the files that Plotgres needs, for output: standalone", () => {
  const { files } = JSON.parse(
    readFileSync(`${cwd}/.next/server/app/analytics/[[...path]]/route.js.nft.json`, "utf8"),
  ) as { files: string[] };
  const has = (end: string) => files.some((file) => file.endsWith(end));
  assert.ok(has(`/@plotgres/${process.platform}-${process.arch}/plotgres`), "the program is missing");
  for (const file of [
    "core/lib/worker.js",
    "core/package.json",
    "core/server/plotgres.wasm.br",
    "core/server/plotgres.json",
    "core/server/wasm_exec.js",
    `${process.platform}-${process.arch}/package.json`,
  ]) {
    assert.ok(has(`/@plotgres/${file}`), `${file} is missing`);
  }
});
