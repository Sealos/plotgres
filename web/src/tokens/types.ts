import type { AccessLevel, Named } from "../api/types";
import type { Role } from "../shell/navigation";

type Source = "environment" | "app";

/** Whether there are access tokens and the MCP server, and for how long a token can work. */
export interface ApiSettings {
  enabled: boolean;
  /** Who decided it: the environment of the server, or an administrator here. */
  enabled_source: Source;
  max_days: number;
  max_days_source: Source;
  mcp: boolean;
  mcp_source: Source;
  /** After how many days without a sign-in the tokens of people without a password pause. 0 is never. */
  sign_in_days: number;
  sign_in_days_source: Source;
  /** The hosts whose applications people can connect to the MCP server by signing in. */
  application_hosts: readonly string[];
  application_hosts_source: Source;
  /** Whether the public address of the server allows that. */
  can_sign_in: boolean;
  /** Whether a new service token needs the password of the administrator. */
  needs_password: boolean;
  /** Whether it also needs a code of their second factor. */
  needs_code?: boolean;
}

export type Scope =
  | "library:read"
  | "library:write"
  | "schema:read"
  | "sql:run"
  | "schedule:write"
  | "files:write"
  | "admin:read"
  | "admin:write";

/** What a token may be used for, in words, with whether a viewer can have it. What is only for people is useless for a service token. */
export const scopes: readonly {
  value: Scope;
  label: string;
  hint: string;
  forViewers: boolean;
  onlyForPeople?: true;
  onlyForAdministrators?: true;
}[] = [
  {
    value: "library:read",
    label: "Open and run questions and dashboards",
    hint: "Reads their results too, also as files.",
    forViewers: true,
  },
  {
    value: "library:write",
    label: "Change questions and dashboards",
    hint: "Also cards, filters and folders, and new dashboards. To create a question or change what it asks, it needs Run SQL too.",
    forViewers: false,
  },
  {
    value: "schema:read",
    label: "Read tables and columns",
    hint: "Their names, types and comments, and not what is in them.",
    forViewers: false,
  },
  {
    value: "sql:run",
    label: "Run SQL",
    hint: "Reads everything that the database user of a connection can read. Making questions in the query builder needs it too.",
    forViewers: false,
  },
  {
    value: "schedule:write",
    label: "Schedule questions and create alerts",
    hint: "They go on when the token has ended. Alerts that a token makes tell only you.",
    forViewers: false,
    onlyForPeople: true,
  },
  {
    value: "files:write",
    label: "Apply files with questions and dashboards",
    hint: "For the command plotgres apply. It also changes what people outside see through public links. A dry run needs only the first choice.",
    forViewers: false,
    onlyForPeople: true,
  },
  {
    value: "admin:read",
    label: "Export connections, groups and people to files",
    hint: "For the commands plotgres export and plotgres apply --dry-run. It changes nothing.",
    forViewers: false,
    onlyForPeople: true,
    onlyForAdministrators: true,
  },
  {
    value: "admin:write",
    label: "Apply files with connections, groups and people",
    hint: "Anyone who has the token decides who can see which data. It cannot create administrators or end accounts.",
    forViewers: false,
    onlyForPeople: true,
    onlyForAdministrators: true,
  },
];

export const scopeName = (scope: string) => scopes.find(({ value }) => value === scope)?.label ?? scope;

/** An access token, without its secret: that is only in the answer that made it. */
export interface Token {
  id: string;
  name: string;
  scopes: readonly string[];
  /** The person whose access it has. null for a service token. */
  user: Named | null;
  /** Only of a service token. */
  role: Role | null;
  /** The host of the application that got it when its person signed in. null for a token that somebody made. */
  application: string | null;
  grants: readonly { connection: Named; access: AccessLevel }[];
  created_by: Named | null;
  created_at: string;
  expires_at: string;
  last_used_at: string | null;
  expired: boolean;
  /** When it pauses unless its person signs in before. null if that never happens. */
  pauses_at: string | null;
  paused: boolean;
  /** Whether it is of an application whose host is not allowed any more. */
  stopped: boolean;
  /** Whether its person has something from groups of a provider, which a sign-in with a password would end. */
  has_groups: boolean;
}

export interface OwnTokens {
  enabled: boolean;
  mcp: boolean;
  /** The hosts whose applications can connect by signing in now. */
  application_hosts: readonly string[];
  max_days: number;
  /** Whether a new token needs the password of the person. */
  needs_password: boolean;
  /** Whether it also needs a code of their second factor. */
  needs_code?: boolean;
  tokens: readonly Token[];
}

export interface TokenPage {
  tokens: readonly Token[];
  next_before: string | null;
}

export interface CreatedToken {
  token: Token;
  secret: string;
}

/** For people who can sign in again in two ways. */
export const throughProvider =
  "Do it through your provider: a password ends what your groups give you, also for your tokens.";

/** What an application asks a person for, and who it is. */
export interface AskedAccess {
  name: string;
  host: string;
  /** Whether the answer goes to a program on this computer, which could be any. */
  on_computer: boolean;
  scopes: readonly string[];
  max_days: number;
  needs_password: boolean;
  /** Whether it also needs a code of their second factor. */
  needs_code?: boolean;
  /** Whether the person has to sign in again before they can agree. */
  paused: boolean;
  /** Whether the person has something from groups, which a sign-in with a password ends. */
  has_groups: boolean;
  /** Why nobody can agree, for whoever makes the application. */
  problem: string | null;
  /** Leads back to the application, without anything allowed. */
  decline_url: string;
}

export const apiSettingsPath = "/api/api-settings";
export const ownTokensPath = "/api/account/tokens";
export const allTokensPath = "/api/tokens";

/** How long a token can work, up to what an administrator allows. */
export function endsWithin(maxDays: number): { value: string; label: string }[] {
  const days = [7, 30, 90, 180, 365].filter((choice) => choice < maxDays);
  return [...days, maxDays].map((choice) => ({
    value: String(choice),
    label: `After ${String(choice)} ${choice === 1 ? "day" : "days"}`,
  }));
}

/** The one that is chosen at first: a month, or less if that is not allowed. */
export const usualEnd = (maxDays: number) => String(Math.min(30, maxDays));

/** Whether a token pauses before it ends. If it ends first, a date for the pause only confuses. */
export const willPause = ({ expired, expires_at, pauses_at }: Token) =>
  !expired && pauses_at !== null && Date.parse(pauses_at) < Date.parse(expires_at);
