import { storageName } from "../address";
import type { Receiver } from "./types";

/*
 * To whom a person agreed to send something, for each connection and in this browser. If it goes to another model, they
 * read again what is sent.
 */
const keyFor = (userId: string, connectionId: string) => storageName(`sqlHelp.${userId}.${connectionId}`);
const nameOf = ({ host, model }: Receiver) => `${host} ${model}`;

export function hasAgreed(userId: string, connectionId: string, receiver: Receiver): boolean {
  try {
    return localStorage.getItem(keyFor(userId, connectionId)) === nameOf(receiver);
  } catch {
    return false; // Storage is blocked.
  }
}

export function noteAgreement(userId: string, connectionId: string, receiver: Receiver) {
  try {
    localStorage.setItem(keyFor(userId, connectionId), nameOf(receiver));
  } catch {
    // Storage is blocked: they read it each time.
  }
}
