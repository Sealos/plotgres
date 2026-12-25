import { useSyncExternalStore } from "react";

// The open modal dialogs, the topmost last. The browser knows them too, but does
// not say when they change.
let dialogs: readonly HTMLDialogElement[] = [];
const listeners = new Set<() => void>();

function update(next: readonly HTMLDialogElement[]) {
  dialogs = next;
  for (const listener of listeners) {
    listener();
  }
}

/** Returns what to call once the dialog is closed. */
export function addOpenDialog(dialog: HTMLDialogElement): () => void {
  update([...dialogs, dialog]);
  return () => {
    update(dialogs.filter((other) => other !== dialog));
  };
}

let isMovingFocus = false;

/** Opens or closes dialogs. The browser moves the focus with them, and nobody chose the control that gets it. */
export function whileMovingFocus(change: () => void) {
  const before = isMovingFocus;
  isMovingFocus = true;
  try {
    change();
  } finally {
    isMovingFocus = before;
  }
}

/** Whether a control gets the focus only because a dialog opened or closed. */
export const isFocusMoved = () => isMovingFocus;

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The only part of the page that can be used and is announced while it is open. */
export function useTopDialog(): HTMLDialogElement | undefined {
  return useSyncExternalStore(subscribe, () => dialogs.at(-1));
}
