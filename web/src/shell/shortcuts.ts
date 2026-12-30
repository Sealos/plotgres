import { useEffect, useRef, useSyncExternalStore } from "react";

import { storageName } from "../address";
import { isMac } from "../ui";

const fields = 'input, textarea, select, [contenteditable="true"], [role="tree"], [role="menu"], [role="listbox"]';

export const isTyping = ({ target }: Event) => target instanceof Element && target.closest(fields) !== null;

const singleKeysName = storageName("single-keys");
const listeners = new Set<() => void>();
let singleKeys = true;
try {
  singleKeys = localStorage.getItem(singleKeysName) !== "off";
} catch {
  // Storage is blocked: they are on.
}

/** Keys that work alone get in the way of people who speak to their computer, so they can be turned off. */
export function setSingleKeys(on: boolean) {
  singleKeys = on;
  try {
    localStorage.setItem(singleKeysName, on ? "on" : "off");
  } catch {
    // It lasts until the page is closed.
  }
  listeners.forEach((listener) => {
    listener();
  });
}

export const useSingleKeys = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    () => singleKeys,
  );

/** Whether a key belongs to where the focus is, or to what covers the page. */
function isTaken(event: KeyboardEvent): boolean {
  return !singleKeys || event.repeat || isTyping(event) || document.querySelector("dialog[open]") !== null;
}

const isBracket = ({ key }: KeyboardEvent) => key === "[" || key === "]";

/** Whether Ctrl and Alt only are how the keyboard writes a bracket: Windows reports AltGr as both. */
const isAltGraph = (event: KeyboardEvent) => !isMac && event.altKey && event.ctrlKey && isBracket(event);

/** With the key for commands, Enter opens a link in a new tab. */
const opensLink = ({ key, target }: KeyboardEvent) =>
  key === "Enter" && target instanceof Element && target.closest("a[href]") !== null;

/**
 * Keys that act on the page as a whole, by what they type: { r: refresh }. "mod+k" also works
 * while somebody types. The last ones to be shown come first.
 */
export function useShortcuts(actions: Readonly<Record<string, (() => void) | undefined>>) {
  const latest = useRef(actions);
  useEffect(() => {
    latest.current = actions;
  });
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      // The SQL editor runs with both of them.
      const isEither = event.key === "Enter";
      const mod = isEither
        ? event.metaKey || event.ctrlKey
        : isMac
          ? event.metaKey
          : event.ctrlKey && !isAltGraph(event);
      const other = !isEither && (isMac ? event.ctrlKey : event.metaKey);
      // Many keyboards have the brackets behind Alt.
      const isPlain = !other && (!event.altKey || isBracket(event)) && !(mod && event.shiftKey);
      if (
        event.defaultPrevented ||
        !isPlain ||
        opensLink(event) ||
        (mod ? document.querySelector("dialog[open]") !== null : isTaken(event))
      ) {
        return;
      }
      const action = latest.current[`${mod ? "mod+" : ""}${event.key.toLowerCase()}`];
      if (action !== undefined) {
        event.preventDefault();
        action();
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
    };
  }, []);
}

/** How long the key for commands is held before the hints appear. Longer than a shortcut takes. */
const holding = 450;

/** While the key for commands is held, every button shows its keys. */
export function useHints() {
  useEffect(() => {
    const root = document.documentElement;
    let timer: number | undefined;
    const hide = () => {
      window.clearTimeout(timer);
      delete root.dataset.hints;
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.repeat) {
        return;
      }
      hide();
      if (event.key === (isMac ? "Meta" : "Control")) {
        timer = window.setTimeout(() => {
          root.dataset.hints = "";
        }, holding);
      }
    };
    document.addEventListener("keydown", onKeyDown, { capture: true });
    document.addEventListener("keyup", hide, { capture: true });
    // Its release would go to the other window.
    window.addEventListener("blur", hide);
    // Nor does the page hear of it after a shortcut of the system, such as that for a screenshot.
    const onPointerMove = (event: PointerEvent) => {
      if (root.dataset.hints !== undefined && !(isMac ? event.metaKey : event.ctrlKey)) {
        hide();
      }
    };
    document.addEventListener("pointermove", onPointerMove, { passive: true });
    return () => {
      hide();
      document.removeEventListener("keydown", onKeyDown, { capture: true });
      document.removeEventListener("keyup", hide, { capture: true });
      window.removeEventListener("blur", hide);
      document.removeEventListener("pointermove", onPointerMove);
    };
  }, []);
}

/** The first field on the page that narrows a list. */
export function focusSearch() {
  [...document.querySelectorAll<HTMLInputElement>("[data-search]")].find((field) => field.checkVisibility())?.select();
}

/** What the dialog about the keyboard lists. */
export const shortcuts: readonly {
  title: string;
  /** Not on phones, which do not show what they act on. */ onlyWide?: boolean;
  keys: readonly (readonly [keys: string, does: string])[];
}[] = [
  {
    title: "Everywhere",
    keys: [
      ["Mod+K", "Go to a dashboard, a question or a page"],
      ["/", "Search the list"],
      ["C", "Create something"],
      ["G", "Then the letter shown in the navigation: go to that page"],
      ["?", "Show this list"],
      ["Mod", "Hold it to see the keys of every button"],
    ],
  },
  {
    title: "Open tabs",
    onlyWide: true,
    keys: [
      ["1 to 9", "Go to that tab"],
      ["[", "Previous tab"],
      ["]", "Next tab"],
      ["W", "Close the tab"],
    ],
  },
  {
    title: "Dashboard",
    keys: [
      ["R", "Refresh"],
      ["E", "Edit"],
      ["F", "Full screen"],
      ["Mod+P", "Print or save as PDF"],
    ],
  },
  {
    title: "Question",
    keys: [
      ["Mod+Enter", "Run the SQL, or what is selected"],
      ["Mod+S", "Save"],
      ["Shift+Alt+F", "Format the SQL"],
      ["T", "Show the table"],
      ["V", "Show the chart"],
      ["B", "Show or hide the pane at the side"],
      ["Mod+P", "Print or save as PDF"],
    ],
  },
  {
    title: "Table of results",
    keys: [
      ["Enter", "Open a cell"],
      ["Mod+C", "Copy what is selected"],
      ["Mod+A", "Select everything"],
    ],
  },
];
