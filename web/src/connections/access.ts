import type { AccessLevel, QuestionKind } from "../api/types";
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

/** What a group can give. It never takes anything away, so there is no None. */
const given: readonly AccessLevel[] = ["view", "explore", "sql"];
export const givenLevels = given.map((value) => ({ value, label: accessNames[value] }));

/** What is left of a level: viewers never get more than View. */
export const cappedBy = (role: Role, level: AccessLevel): AccessLevel => (role === "viewer" && level !== "none" ? "view" : level);

/** What is needed to write or build questions, and to change such a question. */
const editing: Record<QuestionKind, readonly AccessLevel[]> = { sql: ["sql"], builder: ["explore", "sql"] };

/** Only a courtesy, as everything that is hidden: the server decides. */
export const canEdit = (kind: QuestionKind, access: AccessLevel) => editing[kind].includes(access);

/** For somebody who is no administrator and may use none. It says nothing about what there is that they do not see. */
export const withoutConnection = "You do not have access to any connection yet. Ask an administrator for it.";

/** What is needed to see what a database has, and to make lists for it. */
export const mayExplore = (access: AccessLevel) => canEdit("builder", access);

/** The last part of the address of a question that has no other yet. */
export const newQuestionNames: Record<QuestionKind, string> = { sql: "new", builder: "build" };

export const newQuestionPath = (kind: QuestionKind, connectionId?: string) =>
  `/questions/${newQuestionNames[kind]}${connectionId === undefined ? "" : `?connection=${connectionId}`}`;
