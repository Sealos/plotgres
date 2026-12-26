/*
 * A page asks the server only once its code is there. What every page needs is worth asking for while that still loads:
 * the answer waits here for the client that asks for it, which treats it as if it had just sent the request.
 */
export interface Ahead {
  /** In the time of performance.now(). */
  sentAt: number;
  response: Promise<Response>;
}

let waiting: (Ahead & { path: string }) | undefined;

/** Sends a request before the client that wants its answer exists. It takes the place of an earlier one. */
export function askAhead(path: string) {
  waiting = { path, sentAt: performance.now(), response: fetch(path, { method: "GET", headers: { Accept: "application/json" } }) };
  // Whoever takes it handles that it failed.
  waiting.response.catch(() => undefined);
}

/** The request that was sent ahead, for one client only: the next one gets a new answer. */
export function takeAhead(path: string): Ahead | undefined {
  if (waiting?.path !== path) {
    return undefined;
  }
  const taken = waiting;
  waiting = undefined;
  return taken;
}

/** Something happened since that makes the answer wrong. */
export function forgetAhead() {
  waiting = undefined;
}
