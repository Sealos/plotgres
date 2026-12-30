// Puts the npm packages together, each in a folder of its own: from what tsc wrote into lib, from what
// scripts/build-node-server.sh compiled, and from the archives of scripts/build-programs.sh. `npm pack` makes the files of
// them. The file order.txt has the names of the folders in the order in which they can be published.
//
// usage: node scripts/pack.ts VERSION SERVER PROGRAMS FOLDER
import { execFileSync } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { brotliCompressSync, constants } from "node:zlib";

const [version, server, programs, folder] = process.argv.slice(2);
if (version === undefined || server === undefined || programs === undefined || folder === undefined) {
  throw new Error("usage: node scripts/pack.ts VERSION SERVER PROGRAMS FOLDER");
}
/** npm wants a version of three numbers, also for a build that is no release. */
const published = version === "development" ? "0.0.0-development" : version;
const root = fileURLToPath(new URL("../", import.meta.url));
/** npm shows it, and packages of different commits are never the same, which scripts/publish-packages.mjs needs. */
const gitHead = process.env.COMMIT === "" ? undefined : process.env.COMMIT;

interface Manifest {
  [field: string]: unknown;
  peerDependencies?: Record<string, string>;
  optionalDependencies?: Record<string, string>;
}

const read = (name: string) => JSON.parse(readFileSync(`${root}packages/${name}/package.json`, "utf8")) as Manifest;
const write = (name: string, manifest: Manifest) => { writeFileSync(`${folder}/${name}/package.json`, `${JSON.stringify(manifest, null, 2)}\n`); };

/** The systems as Go calls them, and as Node does. src/choice.ts in the core finds the packages by these names. */
const systems = [
  { archive: "linux_amd64", os: "linux", cpu: "x64" },
  { archive: "linux_arm64", os: "linux", cpu: "arm64" },
  { archive: "darwin_amd64", os: "darwin", cpu: "x64" },
  { archive: "darwin_arm64", os: "darwin", cpu: "arm64" },
  { archive: "windows_amd64", os: "win32", cpu: "x64" },
  { archive: "windows_arm64", os: "win32", cpu: "arm64" },
].map((system) => ({ ...system, name: `${system.os}-${system.cpu}` }));

const { license, homepage, repository, publishConfig, engines } = read("core");
for (const { archive, os, cpu, name } of systems) {
  const unpacked = mkdtempSync(`${tmpdir()}/plotgres-`);
  execFileSync("tar", ["-xzf", `${programs}/plotgres_${archive}.tar.gz`, "-C", unpacked]);
  const [from, to] = [`${unpacked}/plotgres_${archive}`, `${folder}/${name}`];
  mkdirSync(to, { recursive: true });
  const program = os === "win32" ? "plotgres.exe" : "plotgres";
  cpSync(`${from}/plotgres`, `${to}/${program}`); // It keeps the right to be executed.
  for (const text of ["LICENSE", "THIRD-PARTY-LICENSES.txt"]) {
    cpSync(`${from}/${text}`, `${to}/${text}`);
  }
  write(name, {
    name: `@plotgres/${name}`, version: published,
    description: `The program of Plotgres for ${os} on ${cpu}. @plotgres/core installs and starts it`,
    license, homepage, repository, os: [os], cpu: [cpu],
    // Yarn keeps packages in archives otherwise, from which nothing can be started.
    preferUnplugged: true, engines, publishConfig, gitHead,
  });
  console.log(`plotgres ${version}: the program for ${name} has ${(statSync(`${to}/${program}`).size / 1e6).toFixed(1)} MB`);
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
  const manifest = read(name);
  delete manifest.devDependencies; // They only matter here.
  manifest.version = published;
  manifest.gitHead = gitHead;
  if (manifest.peerDependencies) {
    manifest.peerDependencies["@plotgres/core"] = published;
  }
  if (name === "core") {
    manifest.optionalDependencies = Object.fromEntries(systems.map((system) => [`@plotgres/${system.name}`, published]));
  }
  write(name, manifest);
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
// The programs come before the core, because npm does not install a core whose dependencies are not there.
writeFileSync(`${folder}/order.txt`, `${[...systems.map(({ name }) => name), ...names].join("\n")}\n`);
console.log(`plotgres ${version}: the server has ${(program.length / 1e6).toFixed(1)} MB, compressed ${(packed.length / 1e6).toFixed(1)} MB`);
