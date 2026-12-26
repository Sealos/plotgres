import { createContext } from "react";

import type { ResultSet } from "../results/resultSet";

/** A part of a chart, such as a bar or a cell: the rows of the result that it stands for. */
export interface ChartPart {
  result: ResultSet;
  rows: readonly number[];
  /** The columns by which the chart placed them. They matter if a part has several rows. */
  places: readonly number[];
  /** The column with the number that was pressed, or with the cell of a table. */
  column?: number;
  /** What people read of it: "Italy, Jan 2026". Without it, its values say it. */
  label?: string;
  /** The same of its series alone, if the chart has one for each group: "Italy", or "Other (4)" for several. */
  group?: string;
}

/** A place on the screen. */
export interface ScreenPoint {
  x: number;
  y: number;
}

/** What the parts of a chart do when somebody presses one. */
export interface PartHandler {
  choose: (part: ChartPart, at: ScreenPoint) => void;
  /** What that is, for buttons: "Go deeper". */
  action: string;
  /**
   * Whether an editor chose it. Then a press on a cell of a table does it, which otherwise only selects the cell: the
   * details of the cell have a button.
   */
  isChosen: boolean;
}

/** Undefined where a chart does nothing, as in the editor. */
export const PartContext = createContext<PartHandler | undefined>(undefined);

/** Below an element, where a menu does not cover it. */
export const pointBelow = (element: Element): ScreenPoint => {
  const { left, bottom, width } = element.getBoundingClientRect();
  return { x: left + Math.min(width / 2, 40), y: bottom };
};
