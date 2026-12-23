import type { Card, DashboardFilter, Named, Place, QuestionInput } from "../api/types";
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

/** The newest first. The first page begins with what is there now. */
export interface VersionPage<Content> extends Page {
  versions: readonly Version<Content>[];
  /** Whether there are others that this person may not see. */
  hidden: boolean;
}

/** All that people save of a question. */
export type QuestionContent = Omit<QuestionInput, "folder_id" | "known_tags" | "version"> & { connection: Named };

/** Its question has the name that it has now. */
export type VersionCard = Omit<Card, "question" | keyof Place> & Place & { question?: Named };

/** All that people save of a dashboard, as this person may see it. */
export interface DashboardContent {
  name: string;
  description: string;
  refresh_seconds: number | null;
  tags: readonly string[];
  filters: readonly DashboardFilter[];
  cards: readonly VersionCard[];
}
