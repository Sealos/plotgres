/* The databases in IndexedDB that keep the data of Plotgres between visits. */

/** From vite.config.ts. Another one means that what older visits left does not fit any more. */
declare const __STORE_MARK__: string;

export const storeName = `plotgres-demo-${__STORE_MARK__}`;
/** PGlite puts its own folder before the name. */
const current = `/pglite/${storeName}`;

function settled<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => { resolve(request.result); };
    request.onerror = () => { reject(request.error ?? new Error("The browser could not use its storage.")); };
  });
}

const allStores = async () =>
  (await indexedDB.databases()).flatMap(({ name }) => (name?.startsWith("/pglite/plotgres-demo") === true ? [name] : []));

/**
 * Whether a first visit was completed. PGlite makes the database when it starts, but
 * database.worker.ts stores the files only when the example is there, all at once.
 */
async function isComplete(name: string): Promise<boolean> {
  const database = await settled(indexedDB.open(name));
  try {
    const [files] = database.objectStoreNames;
    return files !== undefined && (await settled(database.transaction(files).objectStore(files).count())) > 0;
  } finally {
    database.close();
  }
}

/** Whether there is something to go on with, and otherwise whether an older demo left something. */
export async function findStores(): Promise<{ known: boolean; outdated: boolean }> {
  const names = await allStores();
  if (names.includes(current) && (await isComplete(current))) {
    return { known: true, outdated: false };
  }
  const older = await Promise.all(names.filter((name) => name !== current).map(isComplete));
  return { known: false, outdated: older.includes(true) };
}

const remove = (names: string[]) => Promise.all(names.map((name) => settled(indexedDB.deleteDatabase(name))));

export const deleteAllStores = async () => { await remove(await allStores()); };

export const deleteOldStores = async () => { await remove((await allStores()).filter((name) => name !== current)); };
