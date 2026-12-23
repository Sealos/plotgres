/* One PostgreSQL server: PGlite in a thread of its own, which it blocks while it works. */
import { IdbFs, PGlite } from "@electric-sql/pglite";
import { file_fdw } from "@electric-sql/pglite/contrib/file_fdw";

import { type ErrorFields, explain, join, mount } from "./bridge";
import { type DatabaseSetup, type FromDatabase, type PostgresFiles, reasonOf, type SecondDatabase, type ToDatabase, type WorkerScope } from "./messages";

const scope = self as unknown as WorkerScope<ToDatabase, FromDatabase>;

/** The status that PGlite gives to the end of a statement with an error, POSTGRES_MAIN_LONGJMP. */
const leavesStatement = 100;

/** Changes are stored once nothing has happened for this long. */
const storeAfter = 300;

let database: PGlite;
let secondDatabase: PGlite | undefined;
/** Until both can read each other. The server of Plotgres starts meanwhile. */
let combined = Promise.resolve();
/** Why the first could not read from the second, during what runs now. */
const refusals: ErrorFields[] = [];
/**
 * Nothing is stored before somebody asks for it the first time, when the example is
 * complete. Otherwise leaving during the first start would leave half of it.
 */
let complete = false;
/** Undefined if they are only in memory. */
let kept: PatientFiles | undefined;
/** What broke PGlite, for example because the stack was full. */
let crash: unknown;
let timer: ReturnType<typeof setTimeout>;
/** The position that was stored last. */
let stored = "";
/** PGlite must not work meanwhile, or files of different moments would be stored. */
let storing = Promise.resolve();

/** Leaves it to `store` when to store. PGlite itself does it after every statement. */
class PatientFiles extends IdbFs {
  store = () => super.syncToFs();
  override syncToFs = () => Promise.resolve();
}

const engine = (files: PostgresFiles) => ({
  pgliteWasmModule: files.postgres,
  initdbWasmModule: files.initdb,
  fsBundle: files.postgresFiles,
  // Less than usual, because everything is in memory anyway: the buffers, and the log of
  // changes, whose files are 16 MB each otherwise.
  startParams: [...PGlite.defaultStartParams, "-c", "shared_buffers=16MB", "-c", "min_wal_size=2MB", "-c", "max_wal_size=8MB"],
  initDbStartParams: ["--wal-segsize=1"],
});

/** PGlite hides what breaks it, answers as if there were no rows, and may be damaged from then on. */
function noticeCrashes({ Module: engine }: PGlite) {
  const work = engine._PostgresMainLoopOnce.bind(engine);
  engine._PostgresMainLoopOnce = () => {
    try {
      work();
    } catch (error) {
      // This is how it leaves a statement with an ordinary error.
      if ((error as { status?: unknown }).status !== leavesStatement) {
        crash = error;
      }
      throw error;
    }
  };
}

async function open(files: PostgresFiles, { empty, store: name, sql, second }: DatabaseSetup): Promise<string> {
  kept = name === undefined ? undefined : new PatientFiles(name);
  database = await PGlite.create({
    ...engine(files),
    ...(kept === undefined ? {} : { fs: kept }),
    ...(empty === undefined ? {} : { loadDataDir: empty }),
    ...(second === undefined ? {} : { extensions: { file_fdw } }),
  });
  noticeCrashes(database);
  if (sql !== undefined) {
    await database.exec(sql);
  }
  const { rows } = await database.query<{ server_version: string }>("SHOW server_version");
  if (second !== undefined) {
    combined = addSecond(files, empty, second);
    combined.catch(() => undefined); // Whoever uses one of them learns about it.
  }
  return rows[0]?.server_version ?? "";
}

async function addSecond(files: PostgresFiles, empty: Blob | undefined, { sql, combine, filesHere, filesThere }: SecondDatabase) {
  const other = await PGlite.create({ ...engine(files), ...(empty === undefined ? {} : { loadDataDir: empty }) });
  noticeCrashes(other);
  for (const [path, query] of Object.entries(filesThere)) {
    mount(other, path, database, query);
  }
  await other.exec(sql);
  for (const [path, query] of Object.entries(filesHere)) {
    mount(database, path, other, query, (fields) => { refusals.push(fields); });
  }
  await database.exec(combine);
  secondDatabase = other;
}

/** The position in the log of changes. It moves only if something was written. */
async function position(): Promise<string> {
  const { rows } = await database.query<{ position: string }>("SELECT pg_current_wal_insert_lsn()::text AS position");
  return rows[0]?.position ?? "";
}

/**
 * Stores what changed. It is always the state of one moment, from which PostgreSQL recovers
 * as it does after a crash.
 */
async function store(files: PatientFiles) {
  // Half of a transaction would be useless, and asking for the position would disturb it.
  while (database.isInTransaction()) {
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  storing = storing.then(async () => {
    const current = await position();
    if (current !== stored) {
      await files.store();
      stored = current;
    }
  }).catch((error: unknown) => {
    console.warn("The changes could not be stored.", error);
    scope.postMessage({ type: "notStored" });
  });
  await storing;
}

/** Stores soon what no request waits for, such as the history of queries. */
function storeLater(files: PatientFiles) {
  clearTimeout(timer);
  timer = setTimeout(() => { void store(files); }, storeAfter);
}

scope.onmessage = ({ data }) => {
  const work = async () => {
    if (data.type === "open") {
      scope.postMessage({ type: "open", version: await open(data.files, data) });
      return;
    }
    if (data.type === "create") {
      const created = await PGlite.create(engine(data.files));
      scope.postMessage({ type: "created", empty: await created.dumpDataDir("none") });
      return;
    }
    if (data.type === "store") {
      complete = true;
      if (kept !== undefined) {
        await store(kept);
      }
      scope.postMessage({ type: "stored" });
      return;
    }
    await storing;
    await combined;
    refusals.length = 0;
    const sinceRefusal: Uint8Array[] = [];
    const send = (bytes: Uint8Array<ArrayBuffer>) => { scope.postMessage({ type: "data", bytes }, [bytes.buffer]); };
    await (data.second ? secondDatabase ?? database : database).execProtocolRawStream(data.message, {
      syncToFs: false,
      onRawData: (view) => {
        if (crash !== undefined) {
          return; // The end of the answer would say that all is well.
        }
        // It is part of the memory of PGlite.
        const bytes = new Uint8Array(view);
        if (refusals.length === 0) {
          send(bytes);
        } else {
          sinceRefusal.push(bytes);
        }
      },
    });
    if (crash !== undefined) {
      throw new Error(`PGlite crashed: ${reasonOf(crash)}`);
    }
    const refusal = refusals.at(-1);
    if (refusal !== undefined) {
      send(explain(join(sinceRefusal), refusal));
    }
    scope.postMessage({ type: "done" });
    if (kept !== undefined && complete) {
      storeLater(kept);
    }
  };
  work().catch((error: unknown) => { scope.postMessage({ type: "failed", reason: reasonOf(error) }); });
};
