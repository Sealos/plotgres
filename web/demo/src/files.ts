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
const cacheName = "plotgres-demo-files";
/** Undefined if the browser blocks it, as some do in private windows. Some do not even let it ask. */
async function openCache(): Promise<Cache | undefined> {
  try {
    return await caches.open(cacheName);
  } catch {
    return undefined;
  }
}

/** Whoever starts again because the demo does not work gets new files too. */
export async function deleteFiles() {
  try {
    await caches.delete(cacheName);
  } catch {
    // Then none are kept.
  }
}

/**
 * How many bytes of the files no earlier visit left here. GitHub Pages lets browsers keep them for ten minutes only, and
 * with each publication all of them count as new. Their names depend on their content, so a copy is never old.
 */
export async function missingBytes(): Promise<number> {
  const cache = await openCache();
  const sizes = await Promise.all(
    (Object.keys(addresses) as FileName[]).map(async (name) =>
      (await cache?.match(addresses[name]).catch(() => undefined)) === undefined ? __SIZES__[name].packed : 0,
    ),
  );
  return sizes.reduce((sum, size) => sum + size, 0);
}

/** `stored` ends when the copy is there, or could not be made. Then the file is loaded again at the next visit. */
async function find(
  address: string,
  cache: Cache | undefined,
): Promise<{ response: Response; stored?: Promise<void> | undefined }> {
  const kept = await cache?.match(address).catch(() => undefined);
  if (kept !== undefined) {
    return { response: kept };
  }
  const response = await fetch(address);
  // It is only kept once all of it has arrived.
  return { response, stored: response.ok ? cache?.put(address, response.clone()).catch(() => undefined) : undefined };
}

/** Deletes the files of older demos. */
async function tidy(cache: Cache) {
  const current = Object.values(addresses).map((address) => new URL(address, location.href).href);
  await Promise.all(
    (await cache.keys()).filter(({ url }) => !current.includes(url)).map((request) => cache.delete(request)),
  );
}

/** Loads and compiles everything that is not the web app. */
export function loadFiles(onProgress: (loaded: number, total: number) => void) {
  let loaded = 0;
  const opened = openCache();
  opened.then((cache) => cache && tidy(cache)).catch(() => undefined);
  const unpacked = async (name: FileName, response: Response): Promise<ReadableStream<Uint8Array<ArrayBuffer>>> => {
    if (!response.ok || response.body === null) {
      throw new Error(`${name} could not be loaded: ${String(response.status)}`);
    }
    return unpack(response.body, __SIZES__[name], (bytes) => {
      loaded += bytes;
      onProgress(loaded, total);
    });
  };
  /** No copy stays of a file that cannot be used, or that has another size, so the next attempt gets a new one. */
  const read = async <T>(name: FileName, how: (response: Response) => Promise<T>): Promise<T> => {
    const cache = await opened;
    const { response, stored } = await find(addresses[name], cache);
    try {
      return await how(new Response(await unpacked(name, response), wasm));
    } catch (error) {
      await stored;
      await cache?.delete(addresses[name]).catch(() => undefined);
      throw error;
    }
  };
  const compile = (name: FileName) => read(name, (response) => WebAssembly.compileStreaming(response));

  const postgresReady = Promise.all([
    compile("postgres"),
    compile("initdb"),
    read("postgresFiles", (response) => response.blob()),
  ]).then(([module, initdbModule, postgresFiles]): PostgresFiles => ({
    postgres: module,
    initdb: initdbModule,
    postgresFiles,
  }));
  return { postgres: postgresReady, server: compile("server") };
}
