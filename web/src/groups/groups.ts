import type { AccessLevel, AnyGroup, ProviderGroup } from "../api/types";
import type { Role } from "../shell/navigation";

/** The groups at sign-in providers. */
export const groupsPath = "/api/groups";

/** The groups that were made in Plotgres. */
export const peopleGroupsPath = "/api/people-groups";

/** The page of a group. */
export const pageOf = ({ id, provider }: Pick<AnyGroup, "provider"> & { id: string }) =>
  `/users/groups/${provider === null ? "" : "provider/"}${id}`;

export interface GivenAccess {
  connection_id: string;
  name: string;
  access: AccessLevel;
}

/** A group that was made in Plotgres. */
export interface PeopleGroup {
  id: string;
  name: string;
  created_at: string;
  /** How many people are in it. */
  members: number;
  access: readonly GivenAccess[];
}

export interface GroupPerson {
  id: string;
  name: string;
  email: string;
  role: Role;
  active: boolean;
}

export const countPeople = (count: number) => (count === 1 ? "1 person" : `${String(count)} people`);

/** What a group at a sign-in provider gives. */
export interface GroupMapping extends ProviderGroup {
  id: string;
  /** null if it decides only about connections. */
  role: Role | null;
  /** Then only the settings of the server can change the role. */
  role_from_environment: boolean;
  /** How many people of Plotgres were in it at their last sign-in. */
  members: number;
  access: readonly GivenAccess[];
}

export interface GroupProvider {
  id: string;
  name: string;
  /** The claim or the attribute with the groups. */
  source: string;
  /** Whether groups have identifiers there in place of names. */
  identifiers: boolean;
  /** Whether groups may make administrators. */
  administrators: boolean;
}

export interface GroupSettings {
  /** Only those whose groups are read. */
  providers: readonly GroupProvider[];
  groups: readonly GroupMapping[];
  /** null without a limit of its own. */
  session_hours: number | null;
  /** People whose groups could not be read at their last sign-in. */
  unread: readonly { id: string; name: string }[];
  /** Who is administrator only because nobody else could sign in as one. */
  kept: readonly { id: string; name: string }[];
}

const times: Record<number, string> = { 1: "1 hour", 24: "1 day", 72: "3 days", 168: "7 days" };

/** What to offer as the time after which people sign in again. One that was set through the API is there too. */
export function sessionOptions(current: number | null) {
  const hours = [1, 4, 8, 12, 24, 72, 168];
  if (current !== null && !hours.includes(current)) {
    hours.push(current);
    hours.sort((a, b) => a - b);
  }
  return [
    ...hours.map((value) => ({ value: String(value), label: `After ${times[value] ?? `${String(value)} hours`}` })),
    { value: "", label: "As everyone: 7 days without use, 30 days in all" },
  ];
}
