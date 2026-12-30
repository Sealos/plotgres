/** The two channels whose addresses have names. */
export type WebhookChannel = "teams" | "webhook";

export interface Webhook {
  /** null if the server sets it. */
  id: string | null;
  name: string;
}

/** The addresses of both channels, by their names. The addresses themselves are never here. */
export type WebhooksAnswer = Record<
  WebhookChannel,
  {
    /** An administrator can only change what was entered in the app. */
    source: "environment" | "app";
    webhooks: readonly Webhook[];
  }
>;

export interface SavedWebhook {
  id: string;
  name: string;
  /** Only when it was just made. */
  signing_secret: string | null;
}

export const webhooksPath = "/api/webhooks";

/** Which field each error of the server is about. */
export const fieldsOfErrors: Readonly<Record<string, string>> = {
  invalid_name: "name",
  name_taken: "name",
  invalid_address: "address",
  address_required: "address",
  signing_secret_required: "renew",
};
