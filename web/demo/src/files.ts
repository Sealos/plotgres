import initdb from "../generated/initdb.gz?url";
import postgres from "../generated/postgres.gz?url";
import postgresFiles from "../generated/postgresFiles.gz?url";
import server from "../generated/server.gz?url";
import type { FileName, PostgresFiles } from "./messages";

/** The compressed sizes in bytes, from prepare.ts. */
declare const __SIZES__: Record<FileName, number>;

const addresses: Record<FileName, string> = { initdb, postgres, postgresFiles, server };
const wasm = { headers: { "Content-Type": "application/wasm" } };

/** Loads and compiles everything that is not the web app. */
export function loadFiles(onProgress: (loaded: number, total: number) => void) {
  const total = Object.values(__SIZES__).reduce((sum, size) => sum + size, 0);
  let loaded = 0;
  const load = async (name: FileName): Promise<ReadableStream<Uint8Array<ArrayBuffer>>> => {
    const response = await fetch(addresses[name]);
    if (!response.ok || response.body === null) {
      throw new Error(`${name} could not be loaded: ${String(response.status)}`);
    }
    return response.body
      .pipeThrough(
        new TransformStream<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>({
          transform: (chunk, controller) => {
            loaded += chunk.length;
            onProgress(loaded, total);
            controller.enqueue(chunk);
          },
        }),
      )
      .pipeThrough(new DecompressionStream("gzip"));
  };
  const compile = async (name: FileName) => WebAssembly.compileStreaming(new Response(await load(name), wasm));

  const postgresReady = Promise.all([compile("postgres"), compile("initdb"), load("postgresFiles")]).then(
    async ([module, initdbModule, files]): Promise<PostgresFiles> => ({
      postgres: module,
      initdb: initdbModule,
      postgresFiles: await new Response(files).blob(),
    }),
  );
  return { postgres: postgresReady, server: compile("server") };
}
