import styles from "./Kbd.module.css";

export const isMac = /Mac|iPhone|iPad/.test(navigator.userAgent);

/** "Mod" is the key for commands on this computer. */
export const nameKeys = (keys: string) =>
  isMac
    ? keys
        .replace(/Mod\+?/, "⌘")
        .replace("Shift+", "⇧")
        .replace("Alt+", "⌥")
        .replace("Enter", "↵")
    : keys.replace("Mod", "Ctrl");

/** The keys that do the same as what is beside them. Only a hint: screen readers have the name of the control. */
export function Kbd({ keys }: { keys: string }) {
  return (
    <kbd className={styles.keys} aria-hidden="true">
      {nameKeys(keys)}
    </kbd>
  );
}

/**
 * The keys of a button, below it. They wait until somebody points at the button, reaches it with
 * the keyboard, or holds the key for commands, see useHints: always there, they would be noise.
 * A quiet one leaves pointing to the tooltip of its button.
 */
export function Hint({ keys, quiet = false }: { keys: string; quiet?: boolean }) {
  return (
    <kbd className={styles.hint} data-quiet={quiet || undefined} aria-hidden="true">
      {nameKeys(keys)}
    </kbd>
  );
}
