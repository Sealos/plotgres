import { createContext, use } from "react";

import type { ParameterDeclaration } from "../sql/parameters";
import type { Choices, Notice } from "./choices";
import type { Definition, Tables } from "./definition";

export type SectionName = "joins" | "columns" | "filters" | "summaries" | "groups" | "sorts";

/** The question that the parts of the panel show and change. */
export interface Building {
  connectionId: string;
  definition: Definition;
  onChange: (definition: Definition) => void;
  tables: Tables;
  choices: Choices | undefined;
  problems: readonly Notice[];
  warnings: readonly Notice[];
  multiplyingJoins: readonly number[];
  /** The names of the columns of the result, if they are known. */
  names: readonly string[];
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  /** The part whose settings are open, such as filters[2]. */
  open: string | undefined;
  /** `focus` moves the focus to the first of the settings. */
  setOpen: (part: string | undefined, focus?: boolean) => void;
  /** Whether what was just opened wants the focus. */
  wantsFocus: boolean;
  /** Moves the focus to the button that adds to a section, after something in it is gone. */
  focusSection: (section: SectionName) => void;
  sectionId: (section: SectionName) => string;
}

export const BuildingContext = createContext<Building | undefined>(undefined);

export function useBuilding(): Building {
  const building = use(BuildingContext);
  if (building === undefined) {
    throw new Error("This part belongs into the panel of the builder");
  }
  return building;
}
