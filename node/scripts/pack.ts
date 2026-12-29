// Puts the npm packages together, each in a folder of its own, from what tsc wrote into lib and what
// scripts/build-node-server.sh compiled. `npm pack` makes the files of them. The file order.txt has the names of the
// folders in the order in which they can be published.
//
// usage: node scripts/pack.ts VERSION SERVER FOLDER
import { cpSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { brotliCompressSync, constants } from "node:zlib";

const [version, server, folder] = process.argv.slice(2);
if (version === undefined || server === undefined || folder === undefined) {
  throw new Error("usage: node scripts/pack.ts VERSION SERVER FOLDER");
}
/** npm wants a version of three numbers, also for a build that is no release. */
const published = version === "development" ? "0.0.0-development" : version;
const root = fileURLToPath(new URL("../", import.meta.url));

interface Manifest {
  [field: string]: unknown;
  peerDependencies?: Record<string, string>;
}

// The others need this version of the core, so it comes first, also for whoever publishes them.
const names = readdirSync(`${root}packages`).sort((a, b) => Number(b === "core") - Number(a === "core") || a.localeCompare(b));
for (const name of names) {
  const from = `${root}packages/${name}`;
  const to = `${folder}/${name}`;
  mkdirSync(to, { recursive: true });
  cpSync(`${from}/lib`, `${to}/lib`, { recursive: true, filter: (file) => !file.endsWith(".tsbuildinfo") });
  cpSync(`${from}/README.md`, `${to}/README.md`);
  cpSync(`${root}../LICENSE`, `${to}/LICENSE`);
  const manifest = JSON.parse(readFileSync(`${from}/package.json`, "utf8")) as Manifest;
  delete manifest.devDependencies; // They only matter here.
  manifest.version = published;
  if (manifest.peerDependencies) {
    manifest.peerDependencies["@plotgres/core"] = published;
  }
  writeFileSync(`${to}/package.json`, `${JSON.stringify(manifest, null, 2)}\n`);
}

const core = `${folder}/core`;
mkdirSync(`${core}/server`);
cpSync(`${server}/THIRD-PARTY-LICENSES.txt`, `${core}/THIRD-PARTY-LICENSES.txt`);
cpSync(`${server}/wasm_exec.js`, `${core}/server/wasm_exec.js`);
const program = readFileSync(`${server}/plotgres.wasm`);
const packed = brotliCompressSync(program, {
  params: {
    // The best takes a minute. QUALITY=4 is enough for trying something.
    [constants.BROTLI_PARAM_QUALITY]: Number(process.env.QUALITY ?? constants.BROTLI_MAX_QUALITY),
    [constants.BROTLI_PARAM_LGWIN]: constants.BROTLI_MAX_WINDOW_BITS,
    [constants.BROTLI_PARAM_SIZE_HINT]: program.length,
  },
});
writeFileSync(`${core}/server/plotgres.wasm.br`, packed);
writeFileSync(`${core}/server/plotgres.json`, `${JSON.stringify({ size: program.length })}\n`);
writeFileSync(`${folder}/order.txt`, `${names.join("\n")}\n`);
console.log(`plotgres ${version}: the server has ${(program.length / 1e6).toFixed(1)} MB, compressed ${(packed.length / 1e6).toFixed(1)} MB`);
