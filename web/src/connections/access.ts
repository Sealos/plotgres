import type { AccessLevel } from "../api/types";
import type { Role } from "../shell/navigation";

export const accessNames: Record<AccessLevel, string> = {
  none: "None",
  view: "View",
  explore: "Explore",
  sql: "SQL",
};

/**
 * The levels to offer for a user. Viewers never get more than View, so nothing else is
 * offered for them, except the level that they already have.
 */
export const levelsFor = (role: Role | undefined, current?: AccessLevel) =>
  (Object.keys(accessNames) as AccessLevel[])
    .filter((level) => role !== "viewer" || level === "none" || level === "view" || level === current)
    .map((value) => ({ value, label: accessNames[value] }));

export const newQuestionPath = (connectionId: string) => `/questions/new?connection=${connectionId}`;
