import { createContext } from "react";

import type { TableColumn } from "../api/types";
import type { ResultColumn, ResultSet } from "../results/resultSet";
import type { TableSort } from "../results/sorting";
import type { ColorSlot } from "./colors";
import type { ChartEvents } from "./events";
import type { Tiles } from "./mapBackground";
import { type MapMemory, rememberMaps } from "./mapMemory";
import type { ChartSpec } from "./model";

/** What somebody chose on the screen for one chart or table, which nothing else knows of. */
export interface Shown {
  /** The colours that names got, see colors.ts. */
  colors?: Map<string, ColorSlot>;
  /** The series that are switched off. */
  switchedOff?: ReadonlySet<string>;
  /** Whether a chart is shown as a table. */
  asTable?: boolean;
  sort?: (TableSort & ResultColumn) | undefined;
  /** The pictures below a map, or null for its outlines. */
  tiles?: Tiles | null;
  /** The rows and how they are drawn. Only the page of a question asks for them here: a dashboard has them itself. */
  content?:
    | {
        result: ResultSet;
        spec: ChartSpec | undefined;
        columns: readonly TableColumn[];
        events?: ChartEvents | undefined;
      }
    | undefined;
}

/** Lets paper and pictures show a card as it is on the screen. */
export interface ShownMemory {
  read: () => Shown;
  keep: (part: Shown) => void;
  map: MapMemory;
}

export const ShownContext = createContext<ShownMemory | undefined>(undefined);

/** Returns the memory of each card by its key, always the same one. */
export function rememberShown(maps = rememberMaps()): (key: string) => ShownMemory {
  const known = new Map<string, ShownMemory>();
  return (key) => {
    let shown: Shown = {};
    const memory = known.get(key) ?? {
      read: () => shown,
      keep: (part) => {
        shown = { ...shown, ...part };
      },
      map: maps(key),
    };
    known.set(key, memory);
    return memory;
  };
}
