import { readFileSync } from "node:fs";

import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const root = import.meta.dirname;
const generated = `${root}/generated`;

/** Leaves room for the note above the app, however the app uses the height of the window. */
const roomForNote: Plugin = {
  name: "room-for-note",
  enforce: "pre",
  transform: {
    filter: { id: /\/web\/src\/.*\.css$/ },
    handler: (code) => code.replaceAll(/\b100dvh\b/g, "calc(100dvh - var(--demo-note))"),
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

export default defineConfig({
  root,
  // Where website/ publishes it.
  base: "/plotgres/demo/",
  mode: "demo",
  publicDir: "../public",
  plugins: [react(), roomForNote],
  define: { __SIZES__: readFileSync(`${generated}/sizes.json`, "utf8") },
  worker: { format: "es", plugins: () => [withoutUncompressedFiles] },
  build: { outDir: "dist", emptyOutDir: true, assetsInlineLimit: 0, target: "es2023" },
});
