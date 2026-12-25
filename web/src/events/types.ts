import type { Named } from "../api/types";
import type { ChartEvent } from "../charts/events";

/** An event that somebody wrote. */
export interface WrittenEvent extends Pick<ChartEvent, "name" | "description" | "day" | "at"> {
  id: string;
  /** personalFolder if only its author and administrators may know about it. */
  folder_id: string;
  /** A person, or the address of the program that sent it. */
  author: Named;
  by_program?: boolean;
  /** Whether a public link or another site can show it. Only editors learn that. */
  outside: boolean;
  /** Says which text somebody has read, see ReadEvent. */
  updated_at: string;
}

/** An event that visitors see. */
export type ChosenEvent = Pick<WrittenEvent, "id" | "name" | "description" | "day" | "at">;

/** An event for visitors, as it was on the screen. One that they see already needs only its identifier. */
export interface ReadEvent {
  id: string;
  updated_at?: string;
}

/** A question whose rows are events. */
export interface EventQuestion {
  id: string;
  question: Named;
  time_column: string;
  name_column: string;
  folder_id: string;
  author: Named;
}

export interface EventList {
  events: readonly WrittenEvent[];
  /** Whether people wrote earlier ones, which are left out. */
  more: boolean;
  /** The same for what programs sent, which has a limit of its own. */
  more_from_programs: boolean;
  questions: readonly EventQuestion[];
  /** The same for questions. Only for one folder. */
  more_questions: boolean;
  /** Questions in the archive, whose events are missing. Viewers get no names. */
  archived_questions: readonly { name?: string }[];
}

/** What a question gives. */
export interface FoundEvents {
  events: readonly ChartEvent[];
  more: boolean;
  /** How many rows have no name, or no time that a chart could show. */
  skipped: number;
}

export const eventsPath = "/api/events";
export const eventQuestionsPath = "/api/event-questions";
/** What is drawn on the charts of a question or a dashboard in this folder. */
export const drawnEventsPath = (folderId: string) => `${eventsPath}?folder=${encodeURIComponent(folderId)}`;
