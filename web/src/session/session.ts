import { createContext, use } from "react";

import type { ApiClient } from "../api/client";
import type { Account } from "../api/types";

export interface Session {
  user: Account;
  api: ApiClient;
  /** Grows each time the user signs in again after the session ended, also in another tab, when failed requests are worth repeating. */
  renewals: number;
  /** While the user has to sign in again, nothing works. */
  ended: boolean;
  /** Fails if the session goes on. */
  signOut: () => Promise<void>;
  /** Lets an administrator see Plotgres as somebody else. Everything on the screen goes away. */
  beginLook: (userId: string) => Promise<void>;
  endLook: () => Promise<void>;
  /** Shows everywhere what the server answered to a change of a user, if it is the signed-in one. */
  userChanged: (user: Account) => void;
}

export const SessionContext = createContext<Session | undefined>(undefined);

/** The signed-in user. Every screen inside the shell has one. */
export function useSession(): Session {
  const session = use(SessionContext);
  if (session === undefined) {
    throw new Error("useSession needs a signed-in user");
  }
  return session;
}
