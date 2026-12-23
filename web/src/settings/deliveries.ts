import type { Delivery } from "../api/types";
import type { Page } from "../app/PagedView";

export interface DeliveryPage extends Page {
  deliveries: readonly Delivery[];
}

const kinds: Record<string, string> = {
  invitation: "Invitation",
  password_reset: "Password reset by an administrator",
  password_forgotten: "Forgotten password",
  alert: "Alert",
};

/** What a message is about. Another instance can have a newer version, with kinds that this page does not know. */
export const describeKind = ({ kind }: Delivery) => kinds[kind] ?? kind.replaceAll("_", " ");

export const statusNames: Record<Delivery["status"], string> = {
  waiting: "Waiting",
  sent: "Sent",
  failed: "Not sent",
  cancelled: "Cancelled",
};

/**
 * How long until a message can have another state, or null if it is final. One that is being
 * sent changes any moment. While it waits for its next attempt, someone can cancel it or ask
 * for it again, but that is rare.
 */
export function secondsToNextLook({ status, attempts, next_attempt_at: next, finished_at: finished }: Delivery, now = Date.now()): number | null {
  if (status === "waiting") {
    return next === null ? 3 : Math.min(Math.max(Math.ceil((Date.parse(next) - now) / 1000) + 1, 3), 60);
  }
  // It can have been cancelled while it was sent. Then it becomes sent within a minute.
  const justCancelled = status === "cancelled" && attempts > 0 && finished !== null && Math.abs(now - Date.parse(finished)) < 60_000;
  return justCancelled ? 3 : null;
}
