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
      const lower = code.replaceAll(/\b100dvh\b/g, "calc(100dvh - var(--demo-note))");
      // Elsewhere, what is sticky is inside of something that scrolls by itself.
      return id.includes("/shell/") ? lower.replaceAll(/(position: sticky;[^}]*?\btop: )0;/g, "$1var(--demo-note);") : lower;
    },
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

const { collect, write } = licences();

export default defineConfig({
  root,
  // Where website/ publishes it.
  base: "/plotgres/demo/",
  mode: "demo",
  publicDir: "../public",
  plugins: [react(), roomForNote, collect, write],
  define: { __SIZES__: readFileSync(`${generated}/sizes.json`, "utf8") },
  worker: { format: "es", plugins: () => [withoutUncompressedFiles, collect] },
  build: { outDir: "dist", emptyOutDir: true, assetsInlineLimit: 0, target: "es2023" },
});
