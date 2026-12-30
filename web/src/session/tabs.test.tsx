import { act, fireEvent, render, within } from "@testing-library/react";
import { useMemo, useState } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { serve, signInRequired } from "../test/server";
import { readDraft } from "./drafts";
import { SessionGate } from "./SessionGate";
import { useSession } from "./session";
import { useKeepDraft } from "./useKeepDraft";

/*
 * Several tabs of one browser. Each has its own page and its own session storage. They
 * share the cookie and the local storage. Whatever a tab does ends before the next step.
 */
type Person = "ada" | "bob";
const accountOf = (id: Person) => ({ id, name: id, email: `${id}@example.com`, role: "editor" });

/** Unsaved work, as the pages keep it: it is on the screen and in the storage of the tab. */
function Work() {
  const { user, signOut } = useSession();
  const [text, setText] = useState(() => (readDraft(user.id, "q") as { text: string } | null)?.text ?? "");
  useKeepDraft(
    "q",
    useMemo(() => (text === "" ? undefined : { text }), [text]),
  );
  return (
    <>
      <p>{`Page of ${user.id}`}</p>
      <textarea
        aria-label="Work"
        value={text}
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
      <button
        type="button"
        onClick={() => {
          void signOut();
        }}
      >
        Leave
      </button>
    </>
  );
}

/** The storage of one tab. Its entries are its own properties, as those of a real one. */
function createStorage() {
  const entries: Record<string, string> = {};
  const hide = (name: string, value: unknown) => {
    Object.defineProperty(entries, name, { value, enumerable: false });
  };
  hide("getItem", (key: string) => (Object.hasOwn(entries, key) ? entries[key] : null));
  hide("setItem", (key: string, value: string) => {
    entries[key] = value;
  });
  hide("removeItem", (key: string) => {
    Reflect.deleteProperty(entries, key);
  });
  return entries;
}

class Tab {
  asleep = false;
  readonly #storage = createStorage();
  #listeners: [string, (event: Event) => void][] = [];
  #page: { container: HTMLElement; unmount: () => void } | undefined;

  /** Does something in this tab, and waits until nothing happens any more. */
  async #run(action: () => void) {
    vi.stubGlobal("sessionStorage", this.#storage);
    vi.spyOn(window, "addEventListener").mockImplementation((type: string, listener: unknown) => {
      this.#listeners.push([type, listener as (event: Event) => void]);
    });
    vi.spyOn(window, "removeEventListener").mockImplementation((type: string, listener: unknown) => {
      this.#listeners = this.#listeners.filter((each) => each[0] !== type || each[1] !== listener);
    });
    await act(async () => {
      action();
      await new Promise((resolve) => setTimeout(resolve, 2));
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 2)));
  }

  readonly #tell = (event: Event) => {
    for (const [type, listener] of [...this.#listeners]) {
      if (type === event.type) {
        listener(event);
      }
    }
  };

  get #screen() {
    if (this.#page === undefined) {
      throw new Error("The tab is not open.");
    }
    return within(this.#page.container);
  }

  load = () =>
    this.#run(() => {
      this.#page?.unmount();
      this.#listeners = [];
      const router = createMemoryRouter([
        {
          path: "*",
          element: (
            <SessionGate>
              <Work />
            </SessionGate>
          ),
        },
      ]);
      this.#page = render(<RouterProvider router={router} />, {
        container: document.body.appendChild(document.createElement("div")),
      });
    });
  focus = () => {
    this.asleep = false;
    return this.#run(() => {
      this.#tell(new Event("focus"));
    });
  };
  storageChanged = (key: string) =>
    this.#run(() => {
      this.#tell(new StorageEvent("storage", { key }));
    });
  write = (text: string) =>
    this.#run(() => {
      fireEvent.change(this.#screen.getByLabelText("Work"), { target: { value: text } });
    });
  signOut = () =>
    this.#run(() => {
      fireEvent.click(this.#screen.getByRole("button", { name: "Leave", hidden: true }));
    });
  signIn = (person: Person) =>
    this.#run(() => {
      fireEvent.input(this.#screen.getByLabelText("Email"), { target: { value: `${person}@example.com` } });
      fireEvent.input(this.#screen.getByLabelText("Password"), { target: { value: "made-up password" } });
      fireEvent.click(this.#screen.getByRole("button", { name: "Sign in" }));
    });

  /** Such as "ada: some text", or "sign-in". */
  get shown() {
    const page = this.#screen.queryByText(/^Page of/)?.textContent;
    return page === undefined
      ? "sign-in"
      : `${page.slice("Page of ".length)}: ${this.#screen.getByLabelText<HTMLTextAreaElement>("Work").value}`;
  }
  /** What the storage has, of whomever. */
  get kept() {
    return Object.keys(this.#storage)
      .filter((key) => key.startsWith("plotgres.draft."))
      .map((key) => key.split(".")[2]);
  }
}

/** Runs steps such as "A in ada". What each tab shows in the end is the answer. */
async function run(steps: readonly string[]) {
  let session: Person | undefined;
  serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/account": () => (session === undefined ? signInRequired() : Response.json(accountOf(session))),
    "POST /api/session": (body) => {
      session = (body as { email: string }).email.startsWith("ada") ? "ada" : "bob";
      return Response.json(accountOf(session));
    },
    "DELETE /api/session": () => {
      session = undefined;
      return new Response(null, { status: 204 });
    },
  });
  const tabs = new Map<string, Tab>();
  for (const step of steps) {
    const [name = "", action, value = ""] = step.split(" ");
    if (name === "expire") {
      session = undefined;
      continue;
    }
    const tab = tabs.get(name) ?? new Tab();
    if (!tabs.has(name)) {
      tabs.set(name, tab);
      await tab.load();
    }
    const before = localStorage.getItem("plotgres.sign-out");
    switch (action) {
      case "open":
        break;
      case "in":
        await tab.signIn(value as Person);
        break;
      case "out":
        await tab.signOut();
        break;
      case "write":
        await tab.write(value);
        break;
      case "sleep":
        tab.asleep = true;
        break;
      case "focus":
        await tab.focus();
        break;
      case "reload":
        await tab.load();
        break;
      default:
        throw new Error(`There is no step "${step}".`);
    }
    // Browsers tell the other tabs, but not those that sleep.
    if (localStorage.getItem("plotgres.sign-out") !== before) {
      for (const other of tabs.values()) {
        if (other !== tab && !other.asleep) {
          await other.storageChanged("plotgres.sign-out");
        }
      }
    }
  }
  return tabs;
}

beforeEach(() => {
  localStorage.clear();
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/*
 * A sign-out removes only what was written before it, an ended session removes nothing,
 * and nobody sees anything of another person. "sleep" is a tab that the browser does not
 * tell about the others until it gets the focus, is loaded again, or is used.
 */
it.each<[string, string, Record<string, string>]>([
  // A session that ends by itself.
  ["the session expires", "B in ada, B write x, expire, B focus, B in ada", { B: "ada: x" }],
  ["it expires, and the tab is loaded again", "B in ada, B write x, expire, B reload, B in ada", { B: "ada: x" }],
  [
    "it expires, and another tab signs in",
    "B in ada, B write x, A open, expire, B focus, A focus, A in ada, B focus",
    { A: "ada: ", B: "ada: x" },
  ],
  [
    "it expires twice",
    "B in ada, B write x, expire, B focus, B in ada, B write y, expire, B reload, B in ada",
    { B: "ada: y" },
  ],
  [
    "it expires in three tabs",
    "A in ada, B open, C open, A write x, B write y, C write z, expire, A focus, B reload, C focus, A in ada, B in ada, C focus",
    { A: "ada: x", B: "ada: y", C: "ada: z" },
  ],

  // A sign-out before the work.
  [
    "another tab signs in and out while this one shows the sign-in",
    "B open, A open, A in ada, A out, B in ada, B write x, B focus",
    { B: "ada: x" },
  ],
  [
    "the same, and this tab is loaded again",
    "B open, A open, A in ada, A out, B in ada, B write x, B reload",
    { B: "ada: x" },
  ],
  [
    "the same, and the session expires",
    "B open, A open, A in ada, A out, B in ada, B write x, expire, B focus, B in ada",
    { B: "ada: x" },
  ],
  [
    "the same with a tab that sleeps",
    "B open, B sleep, A open, A in ada, A out, B in ada, B write x, B focus",
    { B: "ada: x" },
  ],
  [
    "another person signs in and out before",
    "B open, A open, A in bob, A out, B in ada, B write x, B focus",
    { B: "ada: x" },
  ],
  [
    "two others sign out before",
    "B open, A open, C open, A in ada, A out, C in bob, C out, B in ada, B write x, B focus",
    { B: "ada: x" },
  ],
  [
    "the third tab signs in, and this one follows",
    "B open, A open, A in ada, A out, C open, C in ada, B reload, B write x, B focus",
    { B: "ada: x", C: "ada: " },
  ],
  [
    "a new tab after a sign-out",
    "A open, A in ada, A out, A in ada, C open, C write x, C focus, C reload",
    { C: "ada: x" },
  ],
  ["this tab signed out itself", "B in ada, B out, B in ada, B write x, B focus, B reload", { B: "ada: x" }],

  // A sign-out after the work.
  ["another tab signs out", "B in ada, B write x, A open, A out", { A: "sign-in", B: "sign-in" }],
  ["and the same person comes back", "B in ada, B write x, A open, A out, B in ada", { B: "ada: " }],
  ["a tab that sleeps finds out later", "B in ada, B write x, B sleep, A open, A out, B focus", { B: "sign-in" }],
  [
    "it finds the same person signed in again",
    "B in ada, B write x, B sleep, A open, A out, A in ada, B focus",
    { A: "ada: ", B: "ada: " },
  ],
  ["it is loaded again", "B in ada, B write x, B sleep, A open, A out, A in ada, B reload", { B: "ada: " }],
  [
    "the session had expired here before",
    "B in ada, B write x, expire, B focus, B sleep, A open, A in ada, A out, B in ada",
    { B: "ada: " },
  ],
  [
    "the same, and new work stays",
    "B in ada, B write x, expire, B focus, B sleep, A open, A in ada, A out, B in ada, B write y, B focus",
    { B: "ada: y" },
  ],
  [
    "the same in the sign-in after loading again",
    "B in ada, B write x, expire, B reload, A open, A in ada, A out, B in ada",
    { B: "ada: " },
  ],
  [
    "one of three signs out",
    "A in ada, B open, C open, A write x, B write y, C write z, C sleep, A out, A in ada, B in ada, B write w, C focus, B focus",
    { A: "ada: ", B: "ada: w", C: "ada: " },
  ],
  [
    "the sign-in is on the screen",
    "B in ada, B write x, expire, B reload, A open, A in ada, A out",
    { A: "sign-in", B: "sign-in" },
  ],
  [
    "the same with a tab that sleeps",
    "B in ada, B write x, expire, B reload, B sleep, A open, A in ada, A out, B focus",
    { B: "sign-in" },
  ],

  // Another person.
  [
    "another person after a sign-out",
    "B in ada, B write x, B sleep, A open, A out, A in bob, B focus",
    { A: "bob: ", B: "bob: " },
  ],
  [
    "another person after the session expired",
    "B in ada, B write x, expire, A open, A in bob, B focus",
    { B: "bob: " },
  ],
  ["another person in the dialog of this tab", "B in ada, B write x, expire, B focus, B in bob", { B: "bob: " }],
  ["another person in the sign-in of this tab", "B in ada, B write x, expire, B reload, B in bob", { B: "bob: " }],
  [
    "the first one comes back after another",
    "B in ada, B write x, expire, B reload, B in bob, B out, B in ada",
    { B: "ada: " },
  ],
  [
    "another person signs out, and new work stays",
    "B in ada, B write x, B sleep, A open, A out, A in bob, A out, A in ada, B focus, B write y, B focus",
    { B: "ada: y" },
  ],
  [
    "another person in the third tab",
    "A in ada, B open, A write x, B write y, B sleep, expire, C open, C in bob, C write z, A focus, B focus",
    { A: "bob: ", B: "bob: ", C: "bob: z" },
  ],
])("%s: %s", async (_, steps, shown) => {
  const tabs = await run(steps.split(", "));
  expect(Object.fromEntries(Object.keys(shown).map((name) => [name, tabs.get(name)?.shown]))).toEqual(shown);
  // Nothing of another person is left in the storage either.
  for (const name of Object.keys(shown)) {
    const tab = tabs.get(name);
    if (tab?.shown !== "sign-in") {
      const person = tab?.shown.split(":")[0];
      expect(tab?.kept.filter((owner) => owner !== person)).toEqual([]);
    } else {
      expect(tab.kept).toEqual([]);
    }
  }
});
