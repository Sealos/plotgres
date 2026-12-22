// Compresses what the demo loads besides the web app, into demo/generated: the server,
// which `make demo` compiled, and PGlite. GitHub Pages does not say whether it compresses
// WebAssembly, and a browser cannot show the progress of what is compressed on the way.
import { copyFile, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { promisify } from "node:util";
import { constants, gzip } from "node:zlib";

const target = "demo/generated";
const pglite = "node_modules/@electric-sql/pglite";
const files = {
  server: "../bin/demo.wasm",
  postgres: `${pglite}/dist/pglite.wasm`,
  postgresFiles: `${pglite}/dist/pglite.data`,
  initdb: `${pglite}/dist/initdb.wasm`,
};

await rm(target, { recursive: true, force: true });
await mkdir(target, { recursive: true });
const sizes = await Promise.all(
  Object.entries(files).map(async ([name, path]) => {
    const compressed = await promisify(gzip)(await readFile(path), { level: constants.Z_BEST_COMPRESSION });
    await writeFile(`${target}/${name}.gz`, compressed);
    return [name, compressed.length] as const;
  }),
);
await writeFile(`${target}/sizes.json`, JSON.stringify(Object.fromEntries(sizes)));
await copyFile("../bin/wasm_exec.js", `${target}/wasm_exec.js`);
await copyFile(`${pglite}/LICENSE`, `${target}/pglite-license.txt`);

const megabytes = (bytes: number) => (bytes / 1e6).toFixed(1);
console.log(sizes.map(([name, size]) => `${name} ${megabytes(size)} MB`).join(", "));
