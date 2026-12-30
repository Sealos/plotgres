/* Starts the server in a worker, shows how far it is, and then opens the web app as it is. */
import "../../src/styles/tokens.css";
import "../../src/styles/base.css";
import "./demo.css";
import { redirectFetch } from "./fetch";
import { deleteFiles, missingBytes } from "./files";
import { type FromServer, reasonOf, type ToServer } from "./messages";
import ServerWorker from "./server.worker?worker";
import { deleteAllStores } from "./stores";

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
const title = element("demo-title", HTMLHeadingElement);
const progress = element("demo-progress", HTMLProgressElement);
const actions = element("demo-actions", HTMLParagraphElement);
const retry = element("demo-retry", HTMLButtonElement);
const reset = element("demo-reset", HTMLButtonElement);
const website = element("demo-website", HTMLAnchorElement);
const pictures = element("demo-pictures", HTMLAnchorElement);
const preview = element("demo-preview", HTMLElement);
const startScreen = element("demo-start", HTMLElement);
const note = element("demo-note", HTMLElement);
const dialog = element("demo-dialog", HTMLDialogElement);

/** Ends the demo in this tab, with a reason and what can be done about it. */
function giveUpWith(message: string, why: string, action: { label: string; run: () => void }, canReset: boolean) {
  document.getElementById("root")?.remove();
  note.hidden = true;
  startScreen.hidden = false;
  progress.hidden = true;
  preview.hidden = true;
  text.textContent = message;
  detail.textContent = why;
  retry.textContent = action.label;
  retry.onclick = action.run;
  reset.hidden = !canReset;
  actions.hidden = false;
}

const reload = () => {
  window.location.reload();
};

/** Nothing runs any more. If only files of an older demo are missing, the new one takes over. */
async function doesNotWork(reason: string) {
  console.error(reason);
  leaves = true;
  if ((await window.renewDemo?.()) !== true) {
    leaves = false;
    giveUpWith(
      "The demo does not work here",
      `Check your connection and try again. The demo needs a current Chrome, Firefox or Safari, and about 1.1 GB of free memory. (${reason})`,
      { label: "Try again", run: reload },
      true,
    );
  }
}

/** Undefined if the browser blocks it, because then even asking for it is an error. */
function storageOf(kind: "localStorage" | "sessionStorage"): Storage | undefined {
  try {
    return window[kind];
  } catch {
    return undefined;
  }
}

function clear(storage: Storage | undefined) {
  for (const key of Object.keys(storage ?? {}).filter((name) => name.startsWith("plotgres."))) {
    storage?.removeItem(key);
  }
}

/** Forgets everything of the demo in this browser. */
async function forget() {
  clear(storageOf("localStorage"));
  clear(storageOf("sessionStorage"));
  if (await canStore()) {
    await deleteAllStores();
  }
}

/** The address of a page inside the demo. GitHub Pages has only this one, see 404.astro of the website. */
function restoreAddress() {
  const wanted = new URLSearchParams(window.location.search).get("demo-open");
  if (wanted !== null) {
    history.replaceState(null, "", base + wanted + window.location.hash);
  }
}

const isSupported = () => "WebAssembly" in window && "DecompressionStream" in window && "locks" in navigator;

/** Whether the browser lets this page keep something. Some do not in private windows. */
const canStore = () =>
  new Promise<boolean>((resolve) => {
    const name = "plotgres-demo-check";
    const request = indexedDB.open(name);
    request.onerror = () => {
      resolve(false);
    };
    request.onsuccess = () => {
      request.result.close();
      indexedDB.deleteDatabase(name);
      resolve(true);
    };
  }).catch(() => false); // Some do not even let it ask.

/** Stops what runs in this tab. */
let stop: (() => void) | undefined;

let leaves = false;
// The app asks about unsaved changes, but nobody can stay when everything is deleted, or
// when nothing works any more. This comes before the app adds its question, because the
// first listener is called first.
window.addEventListener("beforeunload", (event) => {
  if (leaves) {
    event.stopImmediatePropagation();
  }
});

function startAgain() {
  stop?.();
  leaves = true;
  forget().then(
    () => {
      window.location.replace(base);
    },
    (error: unknown) => {
      window.alert(reasonOf(error));
    },
  );
}

function showLoading({ loaded, total }: { loaded: number; total: number }) {
  const megabytes = (bytes: number) => (bytes / 1e6).toFixed(1);
  progress.max = total;
  progress.value = loaded;
  text.textContent = `Loading ${megabytes(loaded)} of ${megabytes(total)} MB`;
}

/** That of the first visit, because the connection to the shop keeps it, and the shop has to have the same months. */
function keptTimeZone(): string {
  const storage = storageOf("localStorage");
  const name = "plotgres.demo.zone";
  const zone = storage?.getItem(name) ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
  try {
    storage?.setItem(name, zone);
  } catch {
    // The storage is full. The zone is known for this visit, and that is enough to start.
  }
  return zone;
}

/** Runs the demo until this tab has to give it up. */
async function run() {
  let givenUp = false;
  stop = () => {
    givenUp = true;
  };
  let persistent = await canStore();
  if (givenUp as boolean) {
    return; // Another tab took over meanwhile.
  }
  const server = new ServerWorker();
  stop = () => {
    givenUp = true;
    server.terminate();
  };
  let updated = false;
  const showKept = () => {
    const kept = updated ? "Updated and started again." : "Your changes stay here.";
    element("demo-kept", HTMLSpanElement).textContent = persistent ? kept : "Your changes are gone when you close it.";
  };
  const fail = (reason: string) => {
    if (!givenUp) {
      stop?.();
      void doesNotWork(reason);
    }
  };
  server.onerror = (event) => {
    fail(event.message || "The server could not be loaded.");
  };
  server.addEventListener("message", ({ data }: MessageEvent<FromServer>) => {
    if (data.type === "loading") {
      showLoading(data);
    } else if (data.type === "starting") {
      progress.removeAttribute("value");
      text.textContent = "Starting PostgreSQL and Plotgres. This can take a few seconds";
    } else if (data.type === "notStored") {
      persistent = false;
      showKept();
    } else if (data.type === "notRestarted") {
      void window.renewDemo?.();
    } else if (data.type === "failed") {
      fail(data.reason);
    } else if (data.type === "ready") {
      ({ updated } = data);
      open(data.home).catch((error: unknown) => {
        fail(reasonOf(error));
      });
    }
  });
  const open = async (home: string | undefined) => {
    if (updated) {
      clear(storageOf("sessionStorage")); // Drafts of what is not there any more.
    }
    if (home !== undefined && (updated || window.location.pathname === base)) {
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
  const timeZone = keptTimeZone();
  const example = new URLSearchParams(window.location.search).get("example") ?? undefined;
  server.postMessage({ type: "start", persistent, timeZone, example } satisfies ToServer);
}

/** What some browsers tell about the connection, see the Network Information API. */
interface Connection {
  saveData?: boolean;
  effectiveType?: string;
  /** In megabits for each second. */
  downlink?: number;
}

/**
 * Says how much is loaded and waits for a yes, if the browser says that this matters: to people who save data, and on a
 * connection that is slow in every way. `downlink` alone says nothing, because it is low on a fast line that was not used yet.
 */
async function askFirst() {
  const { connection } = navigator as Navigator & { connection?: Connection };
  const saves = connection?.saveData === true;
  const isSlow = (connection?.effectiveType ?? "4g") !== "4g" && (connection?.downlink ?? 0) < 2;
  if (!(saves || isSlow)) {
    return;
  }
  const missing = await missingBytes();
  if (missing === 0) {
    return;
  }
  const megabytes = Math.round(missing / 1e6) + 1; // One is for the web app.
  const [before, about] = [text.textContent, detail.textContent];
  const show = (asks: boolean) => {
    progress.hidden = asks;
    actions.hidden = !asks;
    website.hidden = asks;
    pictures.hidden = !asks;
  };
  text.textContent = "Load the demo now?";
  // One text, so that screen readers say all of it, also with the button.
  detail.textContent = `It loads about ${String(megabytes)} MB. ${saves ? "Your browser is set to save data." : "Your connection seems to be slow, so this can take minutes."}`;
  retry.setAttribute("aria-describedby", detail.id);
  retry.textContent = "Load the demo";
  reset.hidden = true;
  show(true);
  retry.focus();
  await new Promise<void>((resolve) => {
    retry.onclick = () => {
      resolve();
    };
  });
  title.focus(); // Before the button goes away.
  show(false);
  retry.removeAttribute("aria-describedby");
  text.textContent = before;
  detail.textContent = about;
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
        void doesNotWork(reasonOf(error));
      }
    });
}

function inOtherTab(message: string) {
  giveUpWith(
    message,
    "It can be open in one tab at a time.",
    {
      label: "Use it here",
      run: () => {
        storageOf("sessionStorage")?.setItem("plotgres.demo.take", "");
        reload();
      },
    },
    false,
  );
}

restoreAddress();
// Offered only when the demo does not work, and a file can be the reason. From the note, the files stay.
reset.onclick = () => {
  void deleteFiles().then(startAgain);
};
element("demo-again", HTMLButtonElement).onclick = () => {
  dialog.showModal();
};
dialog.onclose = () => {
  if (dialog.returnValue === "yes") {
    startAgain();
  }
};
if (isSupported()) {
  const steal = typeof storageOf("sessionStorage")?.getItem("plotgres.demo.take") === "string";
  storageOf("sessionStorage")?.removeItem("plotgres.demo.take");
  void askFirst().then(() => {
    // A tab that was just closed or reloaded needs a moment to end.
    takeLock(steal ? { steal } : { signal: AbortSignal.timeout(2000) });
  });
} else {
  giveUpWith(
    "This browser cannot run the demo",
    "It needs a current Chrome, Firefox or Safari.",
    { label: "Try again", run: reload },
    false,
  );
}
