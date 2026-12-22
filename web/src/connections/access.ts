import type { AccessLevel } from "../api/types";

export const accessNames: Record<AccessLevel, string> = {
  none: "None",
  view: "View",
  explore: "Explore",
  sql: "SQL",
};

export const newQuestionPath = (connectionId: string) => `/questions/new?connection=${connectionId}`;
