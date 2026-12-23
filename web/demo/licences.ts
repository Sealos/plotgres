// Writes licences.txt: the licences of everything that the demo consists of, because it
// gives copies of all of it to its visitors. The build fails if one is missing.
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import type { Plugin } from "vite";

const root = import.meta.dirname;
const read = (path: string) => readFileSync(path, "utf8").trim();

/**
 * Libraries inside the WebAssembly files of PGlite, whose package has only its own
 * licence. When PGlite is updated, compare them with the options that
 * `strings pglite.wasm | grep LIBS` or `SELECT * FROM pg_config` shows.
 */
const insidePGlite = {
  PostgreSQL: "postgresql",
  ICU: "icu",
  libxml2: "libxml2",
  libxslt: "libxslt",
  zlib: "zlib",
  LZ4: "lz4",
  Emscripten: "emscripten",
  musl: "musl",
  "LLVM libc++, libc++abi and compiler-rt": "llvm",
};

/** The files with the licence of a package, also those in a folder for them. */
function licenceFiles(folder: string): string[] {
  return readdirSync(folder)
    .filter((name) => /^(?:licen[cs]es?|copying|notice)\b/i.test(name))
    .sort()
    .map((name) => join(folder, name))
    .flatMap((path) => (statSync(path).isDirectory() ? readdirSync(path).map((name) => join(path, name)) : [path]));
}

const section = (title: string, text: string) => `${"=".repeat(80)}\n${title}\n${"=".repeat(80)}\n\n${text}\n`;

function sectionOf(folder: string): string {
  const { name, version } = JSON.parse(read(join(folder, "package.json"))) as { name: string; version: string };
  const files = licenceFiles(folder);
  if (files.length === 0) {
    throw new Error(`${name} has no file with its licence. Add the text to demo/licences.ts.`);
  }
  return section(`${name} ${version}`, files.map(read).join("\n\n"));
}

/** `collect` notes the packages of a bundle, for the workers too, and `write` is for the last bundle, that of the page. */
export function licences(): { collect: Plugin; write: Plugin } {
  const packages = new Set<string>();
  return {
    collect: {
      name: "collect-licences",
      generateBundle(_, bundle) {
        for (const output of Object.values(bundle)) {
          for (const id of output.type === "chunk" ? output.moduleIds : []) {
            // The last one, because pnpm has the packages in folders inside of its own.
            const folder = /^.*\/node_modules\/(?:@[^/]+\/)?[^/]+(?=\/)/.exec(id)?.[0];
            if (folder !== undefined && existsSync(join(folder, "package.json"))) {
              packages.add(folder);
            }
          }
        }
      },
    },
    write: {
      name: "write-licences",
      generateBundle: {
        order: "post",
        handler() {
          const found = [...packages].sort((a, b) => a.replace(/.*node_modules\//, "").localeCompare(b.replace(/.*node_modules\//, "")));
          if (!found.some((folder) => folder.endsWith("/@electric-sql/pglite"))) {
            this.error("The licences of the workers are missing: PGlite is not among the packages.");
          }
          this.emitFile({
            type: "asset",
            fileName: "licences.txt",
            source: [
              "The demo of Plotgres consists of Plotgres and of the software below, under these licences.\n",
              section("Plotgres", read(`${root}/../../LICENSE`)),
              // Go itself and the modules of the server, from scripts/build-demo-server.sh.
              `${read(`${root}/../../bin/demo-licences.txt`)}\n`,
              ...found.map(sectionOf),
              ...Object.entries(insidePGlite).map(([name, file]) => section(`${name}, in PGlite`, read(`${root}/licences/${file}.txt`))),
            ].join("\n"),
          });
        },
      },
    },
  };
}
