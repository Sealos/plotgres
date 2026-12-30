import type { Account, Look } from "../api/types";

/** The account as the server answers with it. */
export interface AccountAnswer extends Omit<Account, "look"> {
  look?: Pick<Look, "id" | "by"> & { seconds_left: number };
}

/**
 * `sentAt` is when the account was asked for, in the time of performance.now(). The rest of a look counts from there, because
 * nobody knows when the server answered: the page may say that it ends a moment too early, but never that there is more time.
 *
 * Somebody who sees Plotgres as another person has the page of a viewer, whatever that person may change: the
 * server refuses every change then. What there is to see is up to the server.
 */
export const accountFrom = ({ look, ...account }: AccountAnswer, sentAt: number): Account =>
  look === undefined
    ? account
    : {
        ...account,
        role: "viewer",
        look: { id: look.id, by: look.by, role: account.role, endsAt: sentAt + look.seconds_left * 1000 },
      };

/** Whose browser this is. While somebody looks, their own unsaved work stays, and nothing is kept for the other person. */
export const ownerOf = ({ id, look }: Account) => look?.by.id ?? id;
