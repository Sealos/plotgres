import { askAhead, forgetAhead } from "../api/ahead";
import { noticeSignOut } from "./drafts";

export const accountPath = "/api/account";

/**
 * Asks who is signed in while the code of the first page still loads. SessionGate takes the answer. A loader of the
 * router does this because it runs together with that code, and only for pages that need a session.
 */
export function askWhoIsSignedIn() {
  // Known from here on, so that SessionGate notices only one that is newer than this request.
  if (noticeSignOut()) {
    forgetAhead();
  }
  askAhead(accountPath);
  return null; // Nothing waits for it.
}
