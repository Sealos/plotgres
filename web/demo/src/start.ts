/* Starts the server in a worker, shows how far it is, and then opens the web app as it is. */
import "../../src/styles/tokens.css";
import "../../src/styles/base.css";
import "./demo.css";
import { redirectFetch } from "./fetch";
import { type FromServer, reasonOf, type ToServer } from "./messages";
import ServerWorker from "./server.worker?worker";

const lockName = "plotgres-demo";
const base = import.meta.env.BASE_URL;

function element<T extends HTMLElement>(id: string, type: new () => T): T {
  const found = document.getElementById(id);
  if (!(found instanceof type)) {
    throw new Error(`index.html has no #${id}`);
  }
  return found;
}

const text = element("demo-text", HTMLParagraphElement);
const detail = element("demo-detail", HTMLParagraphElement);
const progress = element("demo-progress", HTMLProgressElement);
const actions = element("demo-actions", HTMLParagraphElement);
const retry = element("demo-retry", HTMLButtonElement);
const reset = element("demo-reset", HTMLButtonElement);
const startScreen = element("demo-start", HTMLElement);
const note = element("demo-note", HTMLElement);
const dialog = element("demo-dialog", HTMLDialogElement);

/** Ends the demo in this tab, with a reason and what can be done about it. */
function giveUpWith(message: string, why: string, action: { label: string; run: () => void }, canReset: boolean) {
  document.getElementById("root")?.remove();
  note.hidden = true;
  startScreen.hidden = false;
  progress.hidden = true;
  text.textContent = message;
  detail.textContent = why;
  retry.textContent = action.label;
  retry.onclick = action.run;
  reset.hidden = !canReset;
  actions.hidden = false;
}

const reload = () => { window.location.reload(); };

/** Undefined if the browser blocks it, because then even asking for it is an error. */
function storageOf(kind: "localStorage" | "sessionStorage"): Storage | undefined {
  try {
    return window[kind];
  } catch {
    return undefined;
  }
}

/** Forgets everything of the demo in this browser. */
async function forget() {
  for (const storage of [storageOf("localStorage"), storageOf("sessionStorage")]) {
    for (const key of Object.keys(storage ?? {}).filter((name) => name.startsWith("plotgres."))) {
      storage?.removeItem(key);
    }
  }
  if (!(await canStore())) {
    return;
  }
  const databases = await indexedDB.databases();
  await Promise.all(
    databases
      .flatMap(({ name }) => (name?.includes("plotgres-demo") === true ? [name] : []))
      .map((name) => new Promise<void>((resolve, reject) => {
        const request = indexedDB.deleteDatabase(name);
        request.onsuccess = () => { resolve(); };
        request.onerror = () => { reject(request.error ?? new Error("The data of the demo could not be deleted.")); };
      })),
  );
}

/** The address of a page inside the demo. GitHub Pages has only this one, see 404.astro of the website. */
function restoreAddress() {
  const wanted = new URLSearchParams(window.location.search).get("open");
  if (wanted !== null) {
    history.replaceState(null, "", base + wanted + window.location.hash);
  }
}

const isSupported = () =>
  "WebAssembly" in window && "DecompressionStream" in window && "locks" in navigator;

/** Whether the browser lets this page keep something. Some do not in private windows. */
const canStore = () =>
  new Promise<boolean>((resolve) => {
    const name = "plotgres-demo-check";
    const request = indexedDB.open(name);
    request.onerror = () => { resolve(false); };
    request.onsuccess = () => {
      request.result.close();
      indexedDB.deleteDatabase(name);
      resolve(true);
    };
  }).catch(() => false); // Some do not even let it ask.

/** Stops what runs in this tab. */
let stop: (() => void) | undefined;

let startsAgain = false;
// The app asks about unsaved changes, but nobody can stay when everything is deleted. This
// comes before the app adds its question, because the first listener is called first.
window.addEventListener("beforeunload", (event) => {
  if (startsAgain) {
    event.stopImmediatePropagation();
  }
});

function startAgain() {
  stop?.();
  startsAgain = true;
  forget().then(() => { window.location.replace(base); }, (error: unknown) => { window.alert(reasonOf(error)); });
}

function showLoading({ loaded, total }: { loaded: number; total: number }) {
  const megabytes = (bytes: number) => (bytes / 1e6).toFixed(1);
  progress.max = total;
  progress.value = loaded;
  text.textContent = `Loading ${megabytes(loaded)} of ${megabytes(total)} MB`;
}

/** Runs the demo until this tab has to give it up. */
async function run() {
  let givenUp = false;
  stop = () => { givenUp = true; };
  let persistent = await canStore();
  if (givenUp as boolean) {
    return; // Another tab took over meanwhile.
  }
  const server = new ServerWorker();
  stop = () => {
    givenUp = true;
    server.terminate();
  };
  const showKept = () => {
    element("demo-kept", HTMLSpanElement).textContent = persistent
      ? "Your changes stay here."
      : "Your changes are gone when you close it.";
  };
  const fail = (reason: string) => {
    if (!givenUp) {
      stop?.();
      console.error(reason);
      giveUpWith("The demo does not work here", `It needs a current Chrome, Firefox or Safari, and about 1 GB of free memory. (${reason})`,
        { label: "Try again", run: reload }, true);
    }
  };
  server.onerror = (event) => { fail(event.message); };
  server.addEventListener("message", ({ data }: MessageEvent<FromServer>) => {
    if (data.type === "loading") {
      showLoading(data);
    } else if (data.type === "starting") {
      progress.removeAttribute("value");
      text.textContent = "Starting PostgreSQL and Plotgres";
    } else if (data.type === "notStored") {
      persistent = false;
      showKept();
    } else if (data.type === "failed") {
      fail(data.reason);
    } else if (data.type === "ready") {
      open(data.home).catch((error: unknown) => { fail(reasonOf(error)); });
    }
  });
  const open = async (home: string | undefined) => {
    if (home !== undefined && window.location.pathname === base) {
      history.replaceState(null, "", base + home);
    }
    // Rendered by this import, so it has to come last.
    await import("../../src/main");
    showKept();
    document.documentElement.dataset.demo = "";
    startScreen.hidden = true;
    note.hidden = false;
  };

  redirectFetch(server);
  // Loads the web app meanwhile.
  import("../../src/routes").catch(() => undefined);
  const { timeZone } = Intl.DateTimeFormat().resolvedOptions();
  server.postMessage({ type: "start", persistent, timeZone } satisfies ToServer);
}

/** Two tabs cannot use the same files. The one that asks last gets them. */
function takeLock(options: LockOptions) {
  navigator.locks
    .request(lockName, options, async () => {
      await run();
      await new Promise(() => undefined); // Until the tab closes.
    })
    .catch(async (error: unknown) => {
      if (error instanceof DOMException && error.name === "SecurityError") {
        await run(); // The browser blocks locks together with storage, so no other tab has the same files.
      } else {
        throw error;
      }
    })
    .catch((error: unknown) => {
      stop?.();
      if (error instanceof DOMException && error.name === "AbortError") {
        inOtherTab("The demo went on in another tab");
      } else if (error instanceof DOMException && error.name === "TimeoutError") {
        inOtherTab("The demo is open in another tab");
      } else {
        giveUpWith("The demo does not work here", reasonOf(error), { label: "Try again", run: reload }, true);
      }
    });
}

function inOtherTab(message: string) {
  giveUpWith(message, "It can be open in one tab at a time.", {
    label: "Use it here",
    run: () => {
      storageOf("sessionStorage")?.setItem("plotgres.demo.take", "");
      reload();
    },
  }, false);
}

restoreAddress();
reset.onclick = startAgain;
element("demo-again", HTMLButtonElement).onclick = () => { dialog.showModal(); };
dialog.onclose = () => {
  if (dialog.returnValue === "yes") {
    startAgain();
  }
};
if (isSupported()) {
  const steal = typeof storageOf("sessionStorage")?.getItem("plotgres.demo.take") === "string";
  storageOf("sessionStorage")?.removeItem("plotgres.demo.take");
  // A tab that was just closed or reloaded needs a moment to end.
  takeLock(steal ? { steal } : { signal: AbortSignal.timeout(2000) });
} else {
  giveUpWith("This browser cannot run the demo", "It needs a current Chrome, Firefox or Safari.", { label: "Try again", run: reload }, false);
}
