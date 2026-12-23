// Writes licences.txt: the licences of everything that the demo consists of, because it
// gives copies of all of it to its visitors. The build fails if one is missing.
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import type { Plugin } from "vite";

const root = import.meta.dirname;
const pglite = "/@electric-sql/pglite";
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
  // Copied into its own source, src/argsParser.ts.
  "shell-quote": "shell-quote",
};

/**
 * Packages inside the JavaScript of PGlite, which its source maps name. Their texts are in
 * the folder licences. Before you add one, or a version, compare its licence with the text.
 */
const compiledIntoPGlite = ["async-mutex 0.4.1", "tinytar 0.1.0", "tsup 8.5.1"];

/** Those that are in these files of PGlite. Fails for one that is not in the list. */
function packagesInside(files: Iterable<string>): string[] {
  const found = new Set<string>();
  for (const file of files) {
    const { sources } = JSON.parse(read(`${file}.map`)) as { sources: string[] };
    for (const source of sources.filter((path) => path.includes("node_modules"))) {
      // pnpm had it in a folder such as .pnpm/tinytar@0.1.0/node_modules/tinytar.
      const { version, name } = /\.pnpm\/[^/]+?@(?<version>\d[^_(/]*)[^/]*\/node_modules\/(?<name>(?:@[^/]+\/)?[^/]+)\//.exec(source)?.groups ?? {};
      const title = `${name ?? source} ${version ?? ""}`;
      if (!compiledIntoPGlite.includes(title)) {
        throw new Error(`PGlite contains ${title}, whose licence is not known. Add it to demo/licences.ts and demo/licences.`);
      }
      found.add(title);
    }
  }
  return [...found].sort();
}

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
  const filesOfPGlite = new Set<string>();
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
              if (folder.endsWith(pglite)) {
                filesOfPGlite.add(id.replace(/\?.*$/, ""));
              }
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
          if (!found.some((folder) => folder.endsWith(pglite))) {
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
              ...packagesInside(filesOfPGlite).map((title) => section(`${title}, in PGlite`, read(`${root}/licences/${title.replace(/ .*/, "")}.txt`))),
              ...Object.entries(insidePGlite).map(([name, file]) => section(`${name}, in PGlite`, read(`${root}/licences/${file}.txt`))),
            ].join("\n"),
          });
        },
      },
    },
  };
}
