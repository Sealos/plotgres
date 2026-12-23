import { readdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";
import { brotliCompress, constants, gzip } from "node:zlib";

import react from "@vitejs/plugin-react";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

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

const backend = `http://127.0.0.1:${process.env.PLOTGRES_DEV_PORT ?? "8080"}`;

export default defineConfig({
  plugins: [react(), precompress()],
  build: {
    // Data URLs for fonts or scripts would violate the content security policy.
    assetsInlineLimit: 0,
  },
  server: {
    port: Number(process.env.PLOTGRES_DEV_WEB_PORT ?? "5173"),
    strictPort: true,
    proxy: { "/api": backend, "/healthz": backend, "/readyz": backend },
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
});
