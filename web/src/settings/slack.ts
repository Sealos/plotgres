import type { SlackSettings } from "../api/types";

/** null if Slack is not connected. */
export interface SlackAnswer {
  settings: SlackSettings | null;
}

export const slackPath = "/api/slack";

export const methodNames: Record<SlackSettings["method"], string> = {
  webhook: "An incoming webhook, for one channel",
  bot_token: "A bot token, for several channels",
};

/** Which field each error of the server is about. */
export const fieldsOfErrors: Readonly<Record<string, string>> = {
  invalid_secret: "secret",
  secret_required: "secret",
  invalid_default_channel: "default_channel",
  invalid_channels: "channels",
};

/** The channels in a list that someone typed. */
export const channelsIn = (text: string): string[] =>
  text
    .split(",")
    .map((channel) => channel.trim())
    .filter((channel) => channel !== "");
