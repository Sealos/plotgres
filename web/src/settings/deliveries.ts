import type { Delivery } from "../api/types";
import type { Page } from "../app/PagedView";

export interface DeliveryPage extends Page {
  deliveries: readonly Delivery[];
}

const kinds: Record<string, string> = {
  invitation: "Link to choose a password",
  password_reset: "Password reset by an administrator",
  password_forgotten: "Forgotten password",
};

/** What a message is about. Another instance can have a newer version, with kinds that this page does not know. */
export const describeKind = ({ kind }: Delivery) => kinds[kind] ?? kind.replaceAll("_", " ");

export const statusNames: Record<Delivery["status"], string> = {
  waiting: "Waiting",
  sent: "Sent",
  failed: "Not sent",
  cancelled: "Cancelled",
};
