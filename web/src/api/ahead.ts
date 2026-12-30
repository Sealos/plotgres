import { onServer } from "../address";

/*
 * A page asks the server only once its code is there. What every page needs is worth asking for while that still loads:
 * the answer waits here for the client that asks for it, which treats it as if it had just sent the request.
 */
export interface Ahead {
  /** In the time of performance.now(). */
  sentAt: number;
  response: Promise<Response>;
  /** Ends the request. The answer then fails with the reason, as when fetch gets a signal. */
  stop: (reason?: unknown) => void;
}

let waiting: (Ahead & { path: string }) | undefined;

/** In milliseconds. The router begins again at once when an address leads to another one. */
const sameMoment = 1000;

/** Sends a request before the client that wants its answer exists. It takes the place of an earlier one, unless that was sent just now. */
export function askAhead(path: string) {
  if (waiting?.path === path && performance.now() - waiting.sentAt < sameMoment) {
    return;
  }
  forgetAhead();
  const controller = new AbortController();
  waiting = {
    path,
    sentAt: performance.now(),
    response: fetch(onServer(path), {
      method: "GET",
      headers: { Accept: "application/json" },
      signal: controller.signal,
    }),
    stop: (reason) => {
      controller.abort(reason);
    },
  };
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

/** When the request was sent whose answer the next client gets, if there is one. */
export const sentAhead = (path: string): number | undefined => (waiting?.path === path ? waiting.sentAt : undefined);

/** Something happened since that makes the answer wrong. Nobody waits for it, so it ends. */
export function forgetAhead() {
  waiting?.stop();
  waiting = undefined;
}
