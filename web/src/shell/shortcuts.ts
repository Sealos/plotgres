import { useEffect, useRef } from "react";

const fields = 'input, textarea, select, [contenteditable="true"], [role="tree"], [role="menu"], [role="listbox"]';

/** Whether a key belongs to where the focus is, or to what covers the page. */
function isTaken(event: KeyboardEvent): boolean {
  return (
    event.defaultPrevented ||
    event.repeat ||
    (event.target instanceof Element && event.target.closest(fields) !== null) ||
    document.querySelector("dialog[open]") !== null
  );
}

/**
 * Keys that act on the page as a whole, by what they type: { r: refresh }. "mod+k" also works
 * while somebody types. The last ones to be shown come first.
 */
export function useShortcuts(actions: Readonly<Record<string, (() => void) | undefined>>) {
  const latest = useRef(actions);
  useEffect(() => { latest.current = actions; });
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const mod = event.metaKey || event.ctrlKey;
      if (event.altKey || (mod ? document.querySelector("dialog[open]") !== null : isTaken(event))) {
        return;
      }
      const action = latest.current[`${mod ? "mod+" : ""}${event.key.toLowerCase()}`];
      if (action !== undefined) {
        event.preventDefault();
        action();
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => { document.removeEventListener("keydown", onKeyDown); };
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
      if (event.key === "Meta" || event.key === "Control") {
        timer = window.setTimeout(() => { root.dataset.hints = ""; }, holding);
      }
    };
    document.addEventListener("keydown", onKeyDown, { capture: true });
    document.addEventListener("keyup", hide, { capture: true });
    // Its release would go to the other window.
    window.addEventListener("blur", hide);
    return () => {
      hide();
      document.removeEventListener("keydown", onKeyDown, { capture: true });
      document.removeEventListener("keyup", hide, { capture: true });
      window.removeEventListener("blur", hide);
    };
  }, []);
}

/** The first field on the page that narrows a list. */
export function focusSearch() {
  [...document.querySelectorAll<HTMLInputElement>("[data-search]")].find((field) => field.checkVisibility())?.select();
}

/** What the dialog about the keyboard lists. */
export const shortcuts: readonly { title: string; keys: readonly (readonly [keys: string, does: string])[] }[] = [
  {
    title: "Everywhere",
    keys: [
      ["Mod+K", "Go to a dashboard, a question or a page"],
      ["/", "Search the list"],
      ["C", "Create something"],
      ["G", "Then the letter in the rail: go to that page"],
      ["?", "Show this list"],
      ["Mod", "Hold it to see the keys of every button"],
    ],
  },
  {
    title: "Open tabs",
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
