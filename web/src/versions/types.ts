import type { Card, Dashboard, Named, Place, QuestionInput } from "../api/types";
import type { Page } from "../app/PagedView";

/** What a question or a dashboard is or was, and who saved it. */
export interface Version<Content> {
  version: number;
  saved_at: string;
  /** null if nobody knows. */
  saved_by: Named | null;
  saved_with_token: boolean;
  /** The version that it repeats. */
  restored_from: number | null;
  content: Content;
}

/** What restoring a version does besides, in sentences. The server works it out before and after with the same code. */
export interface RestoreEffects {
  /** What does not come back. */
  left_out: readonly string[];
  /** What goes, or stops to work. */
  ends: readonly string[];
  /** Who else sees or uses it, such as people without an account. */
  outside: readonly string[];
}

/** The newest first. The first page begins with what is there now. */
export interface VersionPage<Content> extends Page {
  versions: readonly Version<Content>[];
  /** Whether there are others that this person may not see. */
  hidden: boolean;
}

/** All that people save of a question. */
export type QuestionContent = Omit<QuestionInput, "folder_id" | "known_tags" | "version"> & {
  connection: Named;
  /** The question that it reads in place of a table, as it is called now. Absent if this person cannot see it. */
  source_question?: Named;
};

/** Its question has the name that it has now. */
export type VersionCard = Omit<Card, "question" | keyof Place> & Place & { question?: Named };

/** What the API says about a dashboard that is not in its versions: facts, where it is, and what is about this person. */
type NoContent =
  | "id"
  | "version"
  | "created_by"
  | "updated_at"
  | "updated_by"
  | "updated_with_token"
  | "folder_id"
  | "owner"
  | "favourite"
  | "ask"
  | "has_questions";

/** All that people save of a dashboard, as this person may see it. What a dashboard gets new is here too, so that it needs words. */
export type DashboardContent = Omit<Dashboard, NoContent | "cards"> & { cards: readonly VersionCard[] };
