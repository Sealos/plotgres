import { useSyncExternalStore } from "react";

export type ThemeChoice = "system" | "light" | "dark";

/** Also read by public/theme.js, which applies the choice before the first paint. */
const storageKey = "plotgres.theme";

const listeners = new Set<() => void>();
const systemIsDark = window.matchMedia("(prefers-color-scheme: dark)");

function currentChoice(): ThemeChoice {
  const { theme } = document.documentElement.dataset;
  return theme === "light" || theme === "dark" ? theme : "system";
}

function currentTheme(): "light" | "dark" {
  const choice = currentChoice();
  return choice === "system" ? (systemIsDark.matches ? "dark" : "light") : choice;
}

export function setTheme(choice: ThemeChoice) {
  if (choice === "system") {
    delete document.documentElement.dataset.theme;
  } else {
    document.documentElement.dataset.theme = choice;
  }
  try {
    if (choice === "system") {
      localStorage.removeItem(storageKey);
    } else {
      localStorage.setItem(storageKey, choice);
    }
  } catch {
    // Storage is blocked: the choice lasts until the page is closed.
  }
  for (const listener of listeners) {
    listener();
  }
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  systemIsDark.addEventListener("change", listener);
  return () => {
    listeners.delete(listener);
    systemIsDark.removeEventListener("change", listener);
  };
}

/** The choice the user made. */
export function useThemeChoice(): ThemeChoice {
  return useSyncExternalStore(subscribe, currentChoice);
}

/** The theme on screen, for what cannot use CSS variables, such as a canvas. */
export function useTheme(): "light" | "dark" {
  return useSyncExternalStore(subscribe, currentTheme);
}
