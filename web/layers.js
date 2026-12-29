import { readdirSync } from "node:fs";

/**
 * The parts of the web app, the lowest layer first. A part imports only from its own layer and from those below, so that
 * a lower one can be understood, changed and tested without those above. Tests may import everything.
 */
const layers = [
  // They know nothing of the API and of who is signed in.
  ["address", "demo", "plan", "readiness", "richtext", "sql", "ui"],
  // The server, who is signed in, the frame of the pages, and how results look.
  ["api", "app", "charts", "files", "pages", "results", "screens", "secondFactor", "session", "shell", "theme"],
  // What several areas have in common.
  ["builder", "connections", "editor", "events", "groups", "lists", "print", "runs", "schedules", "schema", "sqlhelp", "tokens", "versions", "workspace"],
  // The areas.
  ["account", "activity", "alerts", "dashboards", "deeper", "importing", "library", "pasted", "questions", "recipients", "reports", "settings", "sharing", "users"],
  // What puts them together.
  ["gallery", "main", "routes", "shared", "SignedInLayout"],
];

/** Files that still import from a layer above, and from which parts. Add none: move down what both need. */
const exceptions = {
  "charts/Chart.tsx": ["print"],
  "print/Sheet.tsx": ["dashboards"],
  "print/layout.ts": ["dashboards"],
};

const known = [...layers.flat(), "styles", "test"];
const unknown = readdirSync(new URL("src", import.meta.url))
  .map((name) => name.replace(/\..*$/, ""))
  .filter((name) => name !== "" && !known.includes(name));
if (unknown.length > 0) {
  throw new Error(`Put ${unknown.join(", ")} into a layer in web/layers.js.`);
}

/**
 * @param {string[]} files
 * @param {number} layer
 * @param {readonly string[]} [allowed]
 * @param {string} [src] how these files name the folder src in an import
 */
function rules(files, layer, allowed = [], src = "(\\.\\./)+") {
  const above = layers.slice(layer + 1).flat().filter((part) => !allowed.includes(part));
  // A path that goes in and out of a folder again could lead anywhere.
  const regex = `^${src}(${above.join("|")})([/.]|$)|^\\./\\.|/\\.?/|[^.]/\\.\\./`;
  const message = "This part is in a layer above, or its path has a detour, see web/layers.js. Move down what both need.";
  return {
    files,
    ignores: ["**/*.test.{ts,tsx}"],
    rules: {
      "no-restricted-imports": /** @type {["error", object]} */ (["error", { patterns: [{ regex, message }] }]),
      // The one above does not look at import(), also not in a type.
      "no-restricted-syntax": /** @type {["error", ...object[]]} */ ([
        "error",
        { selector: `:matches(ImportExpression, TSImportType)[source.value=/${regex.replaceAll("/", "\\/")}/]`, message },
        { selector: "ImportExpression[source.type!='Literal']", message: "Write the path as a text in quotes, so that web/layers.js can check it." },
      ]),
    },
  };
}

export const layerRules = [
  ...layers.slice(0, -1).flatMap((parts, layer) => [
    rules(parts.map((part) => `src/${part}/**`), layer),
    rules(parts.map((part) => `src/${part}.{ts,tsx}`), layer, [], "\\./"),
  ]),
  ...Object.entries(exceptions).map(([file, allowed]) =>
    rules([`src/${file}`], layers.findIndex((parts) => parts.some((part) => file.startsWith(`${part}/`))), allowed)),
];
