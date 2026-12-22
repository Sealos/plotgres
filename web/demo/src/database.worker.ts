/* One PostgreSQL server: PGlite in a thread of its own, which it blocks while it works. */
import { PGlite } from "@electric-sql/pglite";

import { type DatabaseSetup, type FromDatabase, type PostgresFiles, reasonOf, type ToDatabase, type WorkerScope } from "./messages";

const scope = self as unknown as WorkerScope<ToDatabase, FromDatabase>;

/** Changes are stored once nothing has happened for this long. */
const storeAfter = 300;

let database: PGlite;
let storeSoon = () => {};

async function open(files: PostgresFiles, { store, sql }: DatabaseSetup): Promise<string> {
  database = await PGlite.create({
    ...(store === undefined ? {} : { dataDir: `idb://${store}`, relaxedDurability: true }),
    pgliteWasmModule: files.postgres,
    initdbWasmModule: files.initdb,
    fsBundle: files.postgresFiles,
  });
  if (sql !== undefined) {
    await database.exec(sql);
  }
  if (store !== undefined) {
    storeSoon = createStoring();
  }
  const { rows } = await database.query<{ server_version: string }>("SHOW server_version");
  return rows[0]?.server_version ?? "";
}

/** The position in the log of changes. It moves only if something was written. */
async function position(): Promise<string> {
  const { rows } = await database.query<{ position: string }>("SELECT pg_current_wal_insert_lsn()::text AS position");
  return rows[0]?.position ?? "";
}

/**
 * PGlite would look for changed files after every statement. What is stored is always the
 * state of one moment, from which PostgreSQL recovers as it does after a crash.
 */
function createStoring() {
  let timer: ReturnType<typeof setTimeout>;
  let stored = "";
  const store = async () => {
    if (database.isInTransaction()) {
      soon();
      return;
    }
    const current = await position();
    if (current !== stored) {
      stored = current;
      await database.syncToFs();
    }
  };
  const soon = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      store().catch((error: unknown) => { console.warn("The changes could not be stored.", error); });
    }, storeAfter);
  };
  return soon;
}

scope.onmessage = ({ data }) => {
  const work = async () => {
    if (data.type === "open") {
      scope.postMessage({ type: "open", version: await open(data.files, data) });
      return;
    }
    await database.execProtocolRawStream(data.message, {
      syncToFs: false,
      onRawData: (view) => {
        // It is part of the memory of PGlite.
        const bytes = new Uint8Array(view);
        scope.postMessage({ type: "data", bytes }, [bytes.buffer]);
      },
    });
    scope.postMessage({ type: "done" });
    storeSoon();
  };
  work().catch((error: unknown) => { scope.postMessage({ type: "failed", reason: reasonOf(error) }); });
};
