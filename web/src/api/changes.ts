type Listener = (path: string) => void;

const listeners = new Set<Listener>();

/** Calls the listener after each request of this page that can have changed something, with its path. Returns what ends that. */
export function onChange(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function announceChange(path: string): void {
  for (const listener of listeners) {
    listener(path);
  }
}
