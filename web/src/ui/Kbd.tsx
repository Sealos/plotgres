import styles from "./Kbd.module.css";

const isMac = /Mac|iPhone|iPad/.test(navigator.userAgent);

/** "Mod" is the key for commands on this computer. */
export const nameKeys = (keys: string) =>
  isMac ? keys.replace("Mod+", "⌘").replace("Shift+", "⇧").replace("Alt+", "⌥").replace("Enter", "↵") : keys.replace("Mod", "Ctrl");

/** The keys that do the same as what is beside them. Only a hint: screen readers have the name of the control. */
export function Kbd({ keys }: { keys: string }) {
  return <kbd className={styles.keys} aria-hidden="true">{nameKeys(keys)}</kbd>;
}
