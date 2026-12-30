import { existsSync, readdirSync, realpathSync } from "node:fs";
import { dirname, isAbsolute, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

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
  [
    "builder",
    "connections",
    "editor",
    "events",
    "groups",
    "lists",
    "print",
    "runs",
    "schedules",
    "schema",
    "sqlhelp",
    "tokens",
    "versions",
    "workspace",
  ],
  // The areas.
  [
    "account",
    "activity",
    "alerts",
    "dashboards",
    "deeper",
    "importing",
    "library",
    "pasted",
    "questions",
    "recipients",
    "reports",
    "settings",
    "sharing",
    "users",
  ],
  // What puts them together.
  ["gallery", "main", "routes", "shared", "SignedInLayout"],
];

/** Files that still import from a layer above, and from which parts. Add none: move down what both need. @type {Record<string, string[] | undefined>} */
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

const src = realpathSync(fileURLToPath(new URL("src/", import.meta.url)));

/** The path within src, with /, or undefined for a file elsewhere. @param {string} path */
function within(path) {
  const inside = relative(src, path);
  return inside.startsWith("..") || isAbsolute(inside) ? undefined : inside.replaceAll("\\", "/");
}
/** @param {string} path within src */
const layerOf = (path) => layers.findIndex((parts) => parts.includes(path.split(/[/.]/, 1)[0] ?? ""));

/**
 * What is wrong with an import, or undefined.
 * @param {string} file that imports
 * @param {unknown} source what stands after "from", or undefined if it is no text
 */
export function problemOf(file, source) {
  const from = within(file);
  if (from === undefined || layerOf(from) === -1) {
    return undefined; // Such as the helpers of the tests.
  }
  if (typeof source !== "string") {
    return "Write the path as a text in quotes, so that web/layers.js can check it.";
  }
  const to = /^\.\.?(\/|$)/.test(source) ? within(resolve(dirname(file), source)) : undefined;
  const part = to?.split(/[/.]/, 1)[0] ?? "";
  if (to === undefined || layerOf(to) <= layerOf(from) || exceptions[from]?.includes(part)) {
    return undefined;
  }
  return `${part} is in a layer above, see web/layers.js. Move down what both need.`;
}

/** @typedef {{ source?: { value?: unknown } | null, argument?: { value?: unknown, literal?: { value?: unknown } } }} Import */

/** A plugin for oxlint, with one rule. It sees every way to import: also import(), export from, and types. */
export default {
  meta: { name: "layers" },
  rules: {
    imports: {
      /** @param {{ filename: string, report: (problem: { node: object, message: string }) => void }} context */
      create(context) {
        // An editor can name it through a link. In tests of the rule, there is no such file.
        const file = existsSync(context.filename) ? realpathSync(context.filename) : context.filename;
        /** @param {Import} node */
        const check = (node) => {
          const message = problemOf(file, (node.source ?? node.argument?.literal ?? node.argument)?.value);
          if (message !== undefined) {
            context.report({ node, message });
          }
        };
        return {
          ImportDeclaration: check,
          ExportAllDeclaration: check,
          /** @param {Import} node */
          ExportNamedDeclaration(node) {
            if (node.source) {
              check(node);
            }
          },
          ImportExpression: check,
          TSImportType: check,
        };
      },
    },
  },
};
