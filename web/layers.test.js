import { describe, it } from "node:test";
import { fileURLToPath } from "node:url";

import { RuleTester } from "oxlint/plugins-dev";

import layers from "./layers.js";

RuleTester.describe = (name, run) => {
  void describe(name, run);
};
RuleTester.it = (name, run) => {
  void it(name, run);
};

const above = "dashboards is in a layer above, see web/layers.js. Move down what both need.";
/** @param {string} path within src @param {string} code */
const fine = (path, code) => ({ filename: fileURLToPath(new URL(`src/${path}`, import.meta.url)), code });
/** @param {string} path @param {string} code @param {string} [message] */
const wrong = (path, code, message = above) => ({ ...fine(path, code), errors: [{ message }] });
const unclear = "Write the path as a text in quotes, so that web/layers.js can check it.";

// Every way to import, because oxlint could change how it shows one of them to a plugin.
new RuleTester({ languageOptions: { parserOptions: { lang: "ts" } } }).run(
  "layers/imports",
  /** @type {Parameters<RuleTester["run"]>[1]} */ (/** @type {unknown} */ (layers.rules.imports)),
  {
    valid: [
      fine("dashboards/a.ts", 'import { b } from "../ui/b";'),
      fine("ui/a.ts", 'import { b } from "./b"; import React from "react"; export { React }; export const c = 1;'),
      fine("ui/a.ts", 'const page = import("../sql/b");'),
      fine("print/layout.ts", 'import { b } from "../dashboards/b";'),
      fine("test/a.ts", 'import { b } from "../dashboards/b";'),
    ],
    invalid: [
      wrong("ui/a.ts", 'import { b } from "../dashboards/b";'),
      wrong("ui/a.ts", 'import "../dashboards/b";'),
      wrong("ui/a.ts", 'import type { B } from "../dashboards/b";'),
      wrong("ui/a.ts", 'export { b } from "../dashboards/b";'),
      wrong("ui/a.ts", 'export * from "../dashboards/b";'),
      wrong("ui/a.ts", 'const page = import("../dashboards/b");'),
      wrong("ui/a.ts", 'type B = import("../dashboards/b").B;'),
      wrong("ui/deep/a.ts", 'import { b } from "../../dashboards";'),
      wrong("ui/a.ts", 'import { b } from "../ui/../dashboards/b";'),
      wrong("address.ts", 'import { b } from "./dashboards/b";'),
      wrong("print/a.ts", 'import { b } from "../dashboards/b";'),
      wrong("ui/a.ts", "const page = import(name);", unclear),
      wrong("ui/a.ts", "const page = import(`../${name}`);", unclear),
    ],
  },
);
