import { storageName } from "../address";
import type { ChosenTheme } from "../api/types";
import { variablesOf } from "./derive";
import { defaultTheme, readyThemes, type Theme } from "./themes";

/**
 * The colours of whoever is signed in, for the next time that a page opens: public/theme.js applies them before the
 * first paint, when nobody knows yet who that is. The sign-out removes them, see SessionGate.
 */
export const colorsKey = storageName("colors");

const listeners = new Set<() => void>();
/** What is on the root element. Nothing is there with Butter, whose colours tokens.css has. */
let shown: Readonly<Record<string, string>> = {};
/** Another one for each change, for what reads the colours itself. */
let version = 0;

/** The build makes tokens.css work without light-dark(), but not what is set here. Such an old browser keeps the default. */
export const canChangeColors = () => CSS.supports("color", "light-dark(#000000, #ffffff)");

/** The theme that the server names. A name that this version does not know is the default. */
export function themeOf(chosen: ChosenTheme | undefined): Theme {
  if (chosen?.own !== undefined) {
    return chosen.own;
  }
  const ready = chosen?.ready ?? defaultTheme;
  return Object.hasOwn(readyThemes, ready) ? readyThemes[ready as keyof typeof readyThemes] : readyThemes[defaultTheme];
}

/** What was kept, if it is what showColors writes. Anything else is forgotten. */
function readKept(): Record<string, string> {
  try {
    const text = localStorage.getItem(colorsKey);
    if (text === null) {
      return {};
    }
    const kept = parse(text);
    if (
      typeof kept === "object" &&
      kept !== null &&
      !Array.isArray(kept) &&
      Object.values(kept).every((value) => typeof value === "string")
    ) {
      return kept as Record<string, string>;
    }
    localStorage.removeItem(colorsKey);
  } catch {
    // Storage is blocked.
  }
  return {};
}

function parse(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

/** Shows the colours of a person on the whole page, and keeps them for the next one. Undefined is for nobody. */
export function showColors(chosen: ChosenTheme | undefined) {
  const theme = canChangeColors() ? themeOf(chosen) : readyThemes[defaultTheme];
  const variables = theme === readyThemes[defaultTheme] ? {} : variablesOf(theme);
  const text = JSON.stringify(variables);
  try {
    if (theme === readyThemes[defaultTheme]) {
      localStorage.removeItem(colorsKey);
    } else if (localStorage.getItem(colorsKey) !== text) {
      localStorage.setItem(colorsKey, text);
    }
  } catch {
    // Storage is blocked: the next page begins with the default, until it knows who is signed in.
  }
  if (JSON.stringify(shown) === text) {
    return;
  }
  const { style } = document.documentElement;
  for (const name of Object.keys(shown)) {
    if (!(name in variables)) {
      style.removeProperty(name);
    }
  }
  for (const [name, value] of Object.entries(variables)) {
    style.setProperty(name, value);
  }
  shown = variables;
  version += 1;
  for (const listener of listeners) {
    listener();
  }
}

/** What public/theme.js applied is on the page already. */
function takeOver() {
  const { style } = document.documentElement;
  shown = Object.fromEntries(
    Object.entries(readKept()).filter(([name, value]) => style.getPropertyValue(name) === value),
  );
}
takeOver();

export function subscribeToColors(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export const colorsVersion = () => version;
