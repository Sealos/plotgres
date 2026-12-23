import type { EmailSettings } from "../api/types";
import { useResource } from "../api/useResource";

/** null if email is not configured. */
export interface EmailAnswer {
  settings: EmailSettings | null;
}

export const emailPath = "/api/email";

/** For administrators. While it is not known, a link can still be handed over. */
export function useCanEmail(): boolean {
  return (useResource<EmailAnswer | undefined>(emailPath).data?.settings ?? null) !== null;
}
