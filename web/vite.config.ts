import { readdir, readFile, writeFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { promisify } from "node:util";
import { brotliCompress, constants, gzip } from "node:zlib";

import react from "@vitejs/plugin-react";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

import { licences } from "./licences";
import { firstLoads, joinedFiles } from "./loading";

const compressible = /\.(html|js|css|svg)$/;

// The server sends these copies as they are, so it never compresses at run time.
function precompress(): Plugin {
  return {
    name: "precompress",
    apply: "build",
    async writeBundle({ dir }) {
      if (dir === undefined) {
        throw new Error("precompress needs an output directory");
      }
      const names = await readdir(dir, { recursive: true });
      await Promise.all(
        names
          .filter((name) => compressible.test(name))
          .map(async (name) => {
            const path = join(dir, name);
            const content = await readFile(path);
            const [br, gz] = await Promise.all([
              promisify(brotliCompress)(content, {
                params: { [constants.BROTLI_PARAM_SIZE_HINT]: content.length },
              }),
              promisify(gzip)(content, { level: constants.Z_BEST_COMPRESSION }),
            ]);
            await Promise.all([writeFile(`${path}.br`, br), writeFile(`${path}.gz`, gz)]);
          }),
      );
    },
  };
}

/** What a visitor with a public link has no use for. Loading it would slow down other people's sites. */
const notForVisitors =
  /\/node_modules\/(?:codemirror|@codemirror|react-router|react-grid-layout|sql-formatter)\/|^src\/(?!shared|address\.ts|dashboards|charts|results|print|app\/(?:saveFile|useRepeat)|questions\/chartSpec|api\/(?:errors|failures|ndjson)|runs\/|editor\/(?:Parameters|PeriodField|ListField|useDependents|settlingContext)|schedules\/words|richtext|sql\/|theme|ui|styles)/;

/** Builds shared.html as a small app of its own, and fails if a part of the signed-in app gets into it. */
function sharedPage(): Plugin {
  return {
    name: "shared-page",
    configureServer({ middlewares }) {
      // As the server does it, see internal/server/shared.go.
      middlewares.use((request, _, next) => {
        request.url = request.url?.replace(/^\/(?:shared|embed\/signed|embed)(?=\?|$)/, "/shared.html");
        next();
      });
    },
    generateBundle(_, bundle) {
      const queue = Object.values(bundle).filter(
        (file) => file.type === "chunk" && file.facadeModuleId?.endsWith("/shared.html") === true,
      );
      if (queue.length !== 1) {
        throw new Error("shared.html is not an entry of the build");
      }
      const seen = new Set(queue);
      for (const file of queue) {
        if (file.type !== "chunk") {
          continue;
        }
        const unwanted = file.moduleIds
          .map((id) => relative(import.meta.dirname, id))
          .find((id) => notForVisitors.test(id));
        if (unwanted !== undefined) {
          throw new Error(`The page of public links would load ${unwanted}`);
        }
        for (const name of [...file.imports, ...file.dynamicImports]) {
          const next = bundle[name];
          if (next !== undefined && !seen.has(next)) {
            seen.add(next);
            queue.push(next);
          }
        }
      }
    },
  };
}

/**
 * Files of the build find each other from where they are, so the same ones work below every path. Pages are not files with an
 * address of their own: the server sends them at many. So what they load begins at the root, and the server puts the path
 * before that, see internal/server/path.go.
 */
const pagesFromTheRoot: Plugin = {
  name: "pages-from-the-root",
  apply: "build",
  transformIndexHtml: { order: "post", handler: (html) => html.replaceAll(/(\s(?:src|href)=")\.\//g, "$1/") },
};

const backend = `http://127.0.0.1:${process.env.PLOTGRES_DEV_PORT ?? "8080"}`;

export default defineConfig(({ command }) => ({
  base: command === "build" ? "./" : "/",
  plugins: [
    react(),
    sharedPage(),
    pagesFromTheRoot,
    precompress(),
    firstLoads(),
    licences(`${import.meta.dirname}/../bin/web-licences.txt`),
  ],
  build: {
    // Data URLs for fonts or scripts would violate the content security policy.
    assetsInlineLimit: 0,
    rolldownOptions: {
      input: ["index.html", "shared.html"],
      output: joinedFiles(),
      // Needed to join files. Nothing imports the two entries.
      preserveEntrySignatures: "allow-extension",
    },
  },
  server: {
    port: Number(process.env.PLOTGRES_DEV_WEB_PORT ?? "5173"),
    strictPort: true,
    proxy: { "/api": backend, "/healthz": backend, "/readyz": backend, "/.well-known": backend },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["src/test/setup.ts"],
    include: ["{src,demo/src}/**/*.test.{ts,tsx}"],
    // Style sheets are empty in tests, except where their text is what is tested.
    css: { include: /\?raw$/ },
    // Only stops what hangs. Loading the editor alone can take seconds on a busy machine.
    testTimeout: 60_000,
    restoreMocks: true,
    unstubGlobals: true,
  },
}));
