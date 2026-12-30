// The licences of the packages that are in a bundle, because whoever gets the bundle gets
// copies of them. scripts/go-licences.sh does the same for the server.
import { existsSync, mkdirSync, readdirSync, readFileSync, realpathSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";

import type { Plugin } from "vite";

/**
 * They ask only for a copy of their text and of the file NOTICE. Before you add one, look at
 * what it asks for: MPL-2.0, for example, wants people to know where the source is.
 */
const allowed = ["0BSD", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT"];

export const read = (path: string) => readFileSync(path, "utf8").trim();

/** The files with the licence of a package, also those in a folder for them. */
function licenceFiles(folder: string): string[] {
  return readdirSync(folder)
    .filter((name) => /^(?:licen[cs]es?|copying|notice)\b/i.test(name))
    .sort()
    .map((name) => join(folder, name))
    .flatMap((path) => (statSync(path).isDirectory() ? readdirSync(path).map((name) => join(path, name)) : [path]));
}

export const section = (title: string, text: string) => `${"=".repeat(80)}\n${title}\n${"=".repeat(80)}\n\n${text}\n`;

function sectionOf(folder: string): string {
  const {
    name,
    version,
    license = "none",
  } = JSON.parse(read(join(folder, "package.json"))) as { name: string; version: string; license?: string };
  if (!allowed.includes(license)) {
    throw new Error(`${name} has the licence ${license}, which is not one of those that web/licences.ts allows.`);
  }
  const files = licenceFiles(folder);
  if (files.length === 0) {
    throw new Error(`${name} has no file with its licence`);
  }
  return section(
    `${name} ${version}`,
    files
      .map(read)
      .join("\n\n")
      // What Vite itself is made of, which is not in the bundle.
      .replace(/\n+# Licenses of bundled dependencies\n[\s\S]*/, ""),
  );
}

/**
 * The folder of the package that a module is from. Vite and Rolldown add small modules of
 * their own to a bundle, which have only a name, such as "\0vite/preload-helper.js".
 */
function folderOf(id: string): string | undefined {
  const [, tool] = /^\0(vite|rolldown)\//.exec(id) ?? [];
  if (tool !== undefined) {
    const vite = realpathSync(join(import.meta.dirname, "node_modules/vite"));
    return tool === "vite" ? vite : dirname(createRequire(join(vite, "package.json")).resolve("rolldown/package.json"));
  }
  // The last one, because pnpm has the packages in folders inside of its own.
  const folder = /^.*\/node_modules\/(?:@[^/]+\/)?[^/]+(?=\/)/.exec(id)?.[0];
  return folder !== undefined && existsSync(join(folder, "package.json")) ? folder : undefined;
}

/** Notes the packages of the bundles that have the plugin `collect`. */
export class Packages {
  private readonly ids = new Map<string, Set<string>>();

  readonly collect: Plugin = {
    name: "collect-licences",
    generateBundle: (_, bundle) => {
      for (const output of Object.values(bundle)) {
        for (const id of output.type === "chunk" ? output.moduleIds : []) {
          const folder = folderOf(id);
          if (folder !== undefined) {
            this.ids.set(folder, (this.ids.get(folder) ?? new Set()).add(id.replace(/\?.*$/, "")));
          }
        }
      }
    },
  };

  /** The files of a package that are in the bundles. */
  files(name: string): string[] {
    return [...this.ids].flatMap(([folder, ids]) => (folder.endsWith(`/node_modules/${name}`) ? [...ids] : []));
  }

  sections(): string[] {
    const name = (folder: string) => folder.replace(/.*node_modules\//, "");
    return [...this.ids.keys()].sort((a, b) => name(a).localeCompare(name(b))).map(sectionOf);
  }
}

const outlines = `Made with Natural Earth, https://www.naturalearthdata.com
Its data is in the public domain. scripts/map-outlines.ts made web/src/charts/outlines.json from it, and scripts/map-countries.ts made countries.json.`;

/** Writes them for the web app, beside the build and not into it. The Dockerfile puts them into the image and the archives. */
export function licences(file: string): Plugin[] {
  const packages = new Packages();
  return [
    packages.collect,
    {
      name: "write-licences",
      apply: (_, { command, mode }) => command === "build" && mode === "production",
      generateBundle: {
        order: "post",
        handler() {
          const sections = packages.sections();
          if (sections.length === 0) {
            this.error("There are no packages in the web app, so their licences are missing.");
          }
          sections.push(section("Natural Earth 1:50m, coastlines, borders and countries", outlines));
          mkdirSync(join(file, ".."), { recursive: true });
          writeFileSync(file, sections.join("\n"));
        },
      },
    },
  ];
}
