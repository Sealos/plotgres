import { useState } from "react";

import { useResource } from "../api/useResource";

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

/** Where messages can go besides email, as administrators named it. */
export interface Channels {
  slack: SlackChannels;
  teams: readonly string[];
  webhook: readonly string[];
}

/** Somebody with an account here, who can get email. */
export interface Person {
  name: string;
  email: string;
}

/** The people to choose from, beginning with this one. Without an answer of the server, there are none. */
export const usePeople = (): readonly Person[] =>
  useResource<{ people?: readonly Person[] }>("/api/people").data?.people ?? [];

/** What can be chosen. Without an answer of the server, it is nothing. */
export function useChannels(): { channels: Channels; loading: boolean } {
  const slack = useResource<SlackChannels>("/api/slack/channels");
  const named = useResource<Pick<Channels, "teams" | "webhook">>("/api/webhooks/names");
  return {
    channels: {
      slack: slack.data ?? { channels: [], default: null },
      teams: named.data?.teams ?? [],
      webhook: named.data?.webhook ?? [],
    },
    loading: slack.loading || named.loading,
  };
}

/** The field of a destination that is no email address. */
export const fieldOf = ({ channel, recipient }: Destination) => `${channel} ${recipient}`;

const same = (a: Destination) => (b: Destination) => a.channel === b.channel && a.recipient === b.recipient;

/** The addresses in a text, separated by lines, commas, semicolons or spaces. */
export const addressesIn = (text: string) => [...new Set(text.split(/[\s,;]+/).filter((address) => address !== ""))];

export type Recipients = ReturnType<typeof useRecipients>;

/** Whom to tell, while it is edited. RecipientFields shows it. */
export function useRecipients(saved: readonly Destination[] | undefined, available: Channels) {
  const [addresses, setAddresses] = useState(
    () =>
      saved
        ?.filter(({ channel }) => channel === "email")
        .map(({ recipient }) => recipient)
        .join("\n") ?? "",
  );
  const [chosen, setChosen] = useState<readonly Destination[]>(() =>
    saved === undefined
      ? available.slack.default === null
        ? []
        : [{ channel: "slack", recipient: available.slack.default }] // An administrator chose it to be suggested.
      : saved.filter(({ channel }) => channel !== "email"),
  );
  const allowed = [
    ...available.slack.channels.map((recipient) => ({ channel: "slack", recipient })),
    ...available.teams.map((recipient) => ({ channel: "teams", recipient })),
    ...available.webhook.map((recipient) => ({ channel: "webhook", recipient })),
  ];
  // One that may not be used any more can still be taken away.
  const [channels] = useState<readonly Destination[]>(() => [
    ...allowed,
    ...chosen.filter((one) => !allowed.some(same(one))),
  ]);
  const gone = chosen.find((one) => !allowed.some(same(one)));
  const destinations: readonly Destination[] = [
    ...addressesIn(addresses).map((recipient) => ({ channel: "email", recipient })),
    ...chosen,
  ];
  return {
    addresses,
    setAddresses,
    /** Adds an address on a line of its own. */
    add: (address: string) => {
      setAddresses([...addressesIn(addresses), address].join("\n"));
    },
    chosen,
    isChosen: (one: Destination) => chosen.some(same(one)),
    choose: (one: Destination, wanted: boolean) => {
      setChosen(wanted ? [...chosen, one] : chosen.filter((other) => !same(one)(other)));
    },
    channels,
    destinations,
    /** The fields to which the refusals of the server belong. */
    refusals: {
      invalid_recipient: "recipients",
      recipient_not_allowed: "recipients",
      too_many_destinations: "recipients",
      // The first one that is not on the list any more. If the list is older, the message stands above the buttons.
      channel_not_allowed: gone === undefined ? "" : fieldOf(gone),
    },
  };
}
