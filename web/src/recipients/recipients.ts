import { useState } from "react";

/** Where a message goes. */
export interface Destination {
  channel: string;
  recipient: string;
}

/** What became of a message about something. */
export interface SentMessage extends Destination {
  status: "waiting" | "sent" | "failed" | "cancelled";
  /** Only for administrators. */
  error?: string;
}

/** The channels of Slack that may be used. */
export interface SlackChannels {
  channels: readonly string[];
  /** null if Slack is not connected. */
  default: string | null;
}

/** The addresses in a text, separated by lines, commas, semicolons or spaces. */
export const addressesIn = (text: string) => [...new Set(text.split(/[\s,;]+/).filter((address) => address !== ""))];

export type Recipients = ReturnType<typeof useRecipients>;

/** Whom to tell, while it is edited. RecipientFields shows it. */
export function useRecipients(saved: readonly Destination[] | undefined, slack: SlackChannels) {
  const [addresses, setAddresses] = useState(() => saved?.filter(({ channel }) => channel === "email").map(({ recipient }) => recipient).join("\n") ?? "");
  const [chosen, setChosen] = useState<readonly string[]>(() => saved === undefined
    ? slack.default === null ? [] : [slack.default] // An administrator chose it to be suggested.
    : saved.filter(({ channel }) => channel === "slack").map(({ recipient }) => recipient));
  // One that may not be used any more can still be taken away.
  const [channels] = useState(() => [...new Set([...slack.channels, ...chosen])]);
  const destinations: readonly Destination[] = [
    ...addressesIn(addresses).map((recipient) => ({ channel: "email", recipient })),
    ...chosen.map((recipient) => ({ channel: "slack", recipient })),
  ];
  return {
    addresses,
    setAddresses,
    chosen,
    setChosen,
    channels,
    destinations,
    /** The fields to which the refusals of the server belong. */
    refusals: {
      invalid_recipient: "recipients",
      recipient_not_allowed: "recipients",
      too_many_destinations: "recipients",
      // The first one that is not on the list any more. If the list is older, the message stands above the buttons.
      channel_not_allowed: `slack ${chosen.find((channel) => !slack.channels.includes(channel)) ?? ""}`,
    },
  };
}
