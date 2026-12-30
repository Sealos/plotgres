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
  report: "Report",
  delivery_failed: "A message that was not sent",
};

/** What a message is about. Another instance can have a newer version, with kinds that this page does not know. */
export const describeKind = ({ kind }: Delivery) => kinds[kind] ?? kind.replaceAll("_", " ");

/** Where a message goes. The channel of a webhook is only known to Slack. */
export function describeRecipient({ channel, recipient }: Pick<Delivery, "channel" | "recipient">): string {
  switch (channel) {
    case "slack":
      return recipient === "webhook" ? "the channel of the webhook in Slack" : `${recipient} in Slack`;
    case "teams":
      return `${recipient} in Teams`;
    case "webhook":
      return `the webhook ${recipient}`;
    default:
      return recipient;
  }
}

const outcomes: Record<Delivery["status"], string> = {
  waiting: "waiting",
  sent: "sent",
  failed: "not sent",
  cancelled: "cancelled",
};

/** "bo@example.com: sent", and why not if that is known. */
export const describeMessage = ({
  status,
  error,
  ...to
}: Pick<Delivery, "channel" | "recipient" | "status"> & { error?: string }) =>
  `${describeRecipient(to)}: ${outcomes[status]}${error === undefined ? "" : `. ${error}`}`;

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
export function secondsToNextLook(
  { status, attempts, next_attempt_at: next, finished_at: finished }: Delivery,
  now = Date.now(),
): number | null {
  if (status === "waiting") {
    return next === null ? 3 : Math.min(Math.max(Math.ceil((Date.parse(next) - now) / 1000) + 1, 3), 60);
  }
  // It can have been cancelled while it was sent. Then it becomes sent within a minute.
  const justCancelled =
    status === "cancelled" && attempts > 0 && finished !== null && Math.abs(now - Date.parse(finished)) < 60_000;
  return justCancelled ? 3 : null;
}
