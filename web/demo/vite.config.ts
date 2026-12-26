import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";

import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

import { licences } from "./licences";

const root = import.meta.dirname;
const generated = `${root}/generated`;

/** Leaves room for the note, which stays above the app, however the app uses the height of the window. */
const roomForNote: Plugin = {
  name: "room-for-note",
  enforce: "pre",
  transform: {
    filter: { id: /\/web\/src\/.*\.css$/ },
    handler: (code, id) => {
      const lower = code.replaceAll(/\b100dvh\b/g, "calc(100dvh - var(--demo-note))")
        // What sticks below the bar of a look, which is above the shell as the note is.
        .replaceAll(/\btop: ([^;]*var\(--look-bar\)[^;]*);/g, "top: calc($1 + var(--demo-note));");
      // Elsewhere, what is sticky is inside of something that scrolls by itself.
      return id.includes("/shell/") ? lower.replaceAll(/(position: sticky;[^}]*?\btop: )0;/g, "$1var(--demo-note);") : lower;
    },
  },
};

/** A script whose name never changes, see there. */
const renew: Plugin = {
  name: "renew",
  generateBundle() {
    this.emitFile({ type: "asset", fileName: "renew.js", source: readFileSync(`${root}/src/renew.js`) });
  },
};

/** PGlite names its files itself, but gets them from prepare.ts. */
const withoutUncompressedFiles: Plugin = {
  name: "without-uncompressed-files",
  generateBundle(_, bundle) {
    for (const [name, { type }] of Object.entries(bundle)) {
      if (type === "asset" && /\b(?:pglite|initdb)-[\w-]+\.(?:wasm|data)$/.test(name)) {
        // eslint-disable-next-line @typescript-eslint/no-dynamic-delete
        delete bundle[name];
      }
    }
  },
};

/**
 * Names what visitors keep in their browser. PostgreSQL cannot read the files of another
 * major version, and old questions may not fit another shop. Migrations are not part of it,
 * because the server applies them to what is there.
 */
function storeMark(): string {
  const wasm = readFileSync(`${root}/../node_modules/@electric-sql/pglite/dist/pglite.wasm`, "latin1");
  const major = /PostgreSQL (\d+)\S* \(PGlite/.exec(wasm)?.[1];
  if (major === undefined) {
    throw new Error("The version of PostgreSQL is not in PGlite where it was. Adapt demo/vite.config.ts.");
  }
  const hash = createHash("sha256");
  for (const file of ["shop.sql", "shop.ts", "support.sql", "support.ts", "combine.sql", "example.ts", "people.sql", "people.ts"]) {
    hash.update(readFileSync(`${root}/src/${file}`));
  }
  return `${major}-${hash.digest("hex").slice(0, 12)}`;
}

const { collect, write } = licences();

export default defineConfig({
  root,
  // Where website/ publishes it.
  base: "/plotgres/demo/",
  mode: "demo",
  publicDir: "../public",
  plugins: [react(), roomForNote, renew, collect, write],
  define: { __SIZES__: readFileSync(`${generated}/sizes.json`, "utf8"), __STORE_MARK__: JSON.stringify(storeMark()) },
  worker: { format: "es", plugins: () => [withoutUncompressedFiles, collect] },
  build: { outDir: "dist", emptyOutDir: true, assetsInlineLimit: 0, target: "es2023" },
});
