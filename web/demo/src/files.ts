import initdb from "../generated/initdb.gz?url";
import postgres from "../generated/postgres.gz?url";
import postgresFiles from "../generated/postgresFiles.gz?url";
import server from "../generated/server.gz?url";
import type { FileName, PostgresFiles } from "./messages";
import { type Sizes, unpack } from "./unpack";

/** From prepare.ts. */
declare const __SIZES__: Record<FileName, Sizes>;

const addresses: Record<FileName, string> = { initdb, postgres, postgresFiles, server };
const wasm = { headers: { "Content-Type": "application/wasm" } };

const total = Object.values(__SIZES__).reduce((sum, { packed }) => sum + packed, 0);
/** What a first visit loads, in megabytes: these files, and about one for the web app. */
export const megabytesToLoad = Math.round(total / 1e6) + 1;

const cacheName = "plotgres-demo-files";
/** Undefined if the browser blocks it, as some do in private windows. */
const openCache = async () => ("caches" in globalThis ? caches.open(cacheName).catch(() => undefined) : undefined);

/**
 * Whether an earlier visit left all files here. GitHub Pages lets browsers keep them for ten minutes only, and with each
 * publication all of them count as new. Their names depend on their content, so a copy with the same name is never old.
 */
export async function areFilesKept(): Promise<boolean> {
  const cache = await openCache();
  if (cache === undefined) {
    return false;
  }
  const found = await Promise.all(Object.values(addresses).map((address) => cache.match(address)));
  return !found.includes(undefined);
}

/** Without a cache, or if it is full, the file is loaded again at the next visit. */
async function find(address: string, cache: Cache | undefined): Promise<Response> {
  const kept = await cache?.match(address).catch(() => undefined);
  if (kept !== undefined) {
    return kept;
  }
  const response = await fetch(address);
  if (response.ok) {
    // It is only kept once all of it has arrived.
    cache?.put(address, response.clone()).catch(() => undefined);
  }
  return response;
}

/** Deletes the files of older demos. */
async function tidy(cache: Cache) {
  const current = Object.values(addresses).map((address) => new URL(address, location.href).href);
  await Promise.all((await cache.keys()).filter(({ url }) => !current.includes(url)).map((request) => cache.delete(request)));
}

/** Loads and compiles everything that is not the web app. */
export function loadFiles(onProgress: (loaded: number, total: number) => void) {
  let loaded = 0;
  const opened = openCache();
  opened.then((cache) => cache && tidy(cache)).catch(() => undefined);
  const load = async (name: FileName): Promise<ReadableStream<Uint8Array<ArrayBuffer>>> => {
    const response = await find(addresses[name], await opened);
    if (!response.ok || response.body === null) {
      throw new Error(`${name} could not be loaded: ${String(response.status)}`);
    }
    return unpack(response.body, __SIZES__[name], (bytes) => {
      loaded += bytes;
      onProgress(loaded, total);
    });
  };
  /** If a file cannot be used, its copy may be the reason, so the next attempt gets a new one. */
  const read = async <T>(name: FileName, how: (response: Response) => Promise<T>): Promise<T> => {
    try {
      return await how(new Response(await load(name), wasm));
    } catch (error) {
      await (await opened)?.delete(addresses[name]).catch(() => undefined);
      throw error;
    }
  };
  const compile = (name: FileName) => read(name, (response) => WebAssembly.compileStreaming(response));

  const postgresReady = Promise.all([compile("postgres"), compile("initdb"), read("postgresFiles", (response) => response.blob())]).then(
    ([module, initdbModule, postgresFiles]): PostgresFiles => ({ postgres: module, initdb: initdbModule, postgresFiles }),
  );
  return { postgres: postgresReady, server: compile("server") };
}
