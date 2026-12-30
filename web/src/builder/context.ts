import { createContext, use } from "react";

import type { ParameterDeclaration } from "../sql/parameters";
import type { Choices, JoinSuggestion, Notice } from "./choices";
import type { Definition, Tables } from "./definition";
import type { Sources } from "./useSources";

export type SectionName =
  | "joins"
  | "formulas"
  | "columns"
  | "filters"
  | "summaries"
  | "groups"
  | "sorts"
  | "limit"
  | "cohort"
  | "box"
  | "histogram";

/** Whether opening something moves the focus: to its first setting, or to a button that moves it. */
export type Focus = boolean | "up" | "down";

/** The question that the parts of the panel show and change. */
export interface Building {
  connectionId: string;
  definition: Definition;
  onChange: (definition: Definition) => void;
  tables: Tables;
  choices: Choices | undefined;
  problems: readonly Notice[];
  warnings: readonly Notice[];
  /** The tables that belong to those of the question. None while that is not known, because those for other tables can be wrong. */
  joinSuggestions: readonly JoinSuggestion[];
  /** The positions of joins that can repeat rows, or undefined while that is not known. */
  multiplyingJoins: readonly number[] | undefined;
  /** The names of the columns of the result, if they are known. */
  names: readonly string[];
  /** Whether the database just answered this question, so nothing keeps it from doing so. */
  isAnswered: boolean;
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  /** The part whose settings are open, such as filters[2]. */
  open: string | undefined;
  setOpen: (part: string | undefined, focus?: Focus) => void;
  /** Whether what was just opened wants the focus. */
  wantsFocus: Focus;
  /** Moves the focus to the button that adds to a section, after something in it is gone. */
  focusSection: (section: SectionName) => void;
  sectionId: (section: SectionName) => string;
  /** The tables and the questions that this one can read. */
  sources: Sources;
  /** What it reads was chosen from them. */
  chooseSource: (key: string) => void;
  /** The name of the question that it reads. */
  sourceName: string | undefined;
}

export const BuildingContext = createContext<Building | undefined>(undefined);

export function useBuilding(): Building {
  const building = use(BuildingContext);
  if (building === undefined) {
    throw new Error("This part belongs into the panel of the builder");
  }
  return building;
}
