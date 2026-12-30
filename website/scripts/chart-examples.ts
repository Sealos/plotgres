// Copies the SQL of docs/examples/charts into docs/chart-examples.md. `make site-check` fails if the two differ.
// `make chart-examples` runs it.
import { writeFileSync } from "node:fs";

import { checkPage } from "../src/chart-examples.ts";

const { page, text, problems } = checkPage();
writeFileSync(page, text);
if (problems.length > 0) {
  console.error(problems.join("\n"));
  process.exitCode = 1;
}
