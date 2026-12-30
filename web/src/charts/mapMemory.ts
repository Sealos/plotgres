import { createContext } from "react";

/** The part of the world that somebody moved a map to. */
export interface MapView {
  center: [latitude: number, longitude: number];
  zoom: number;
  /** What was in view, for a map of another size. */
  bounds?: [southWest: [latitude: number, longitude: number], northEast: [latitude: number, longitude: number]];
}

/** Keeps the view of one map while it is not on the page, for example because the full screen draws it anew. */
export interface MapMemory {
  read: () => MapView | undefined;
  /** Undefined for a map that shows all places. */
  keep: (view: MapView | undefined) => void;
}

/** Without one, a map begins with all places. */
export const MapMemoryContext = createContext<MapMemory | undefined>(undefined);

/** Returns the memory of each map by its key, always the same one. */
export function rememberMaps(): (key: string) => MapMemory {
  const known = new Map<string, MapMemory>();
  return (key) => {
    let view: MapView | undefined;
    const memory = known.get(key) ?? {
      read: () => view,
      keep: (next) => {
        view = next;
      },
    };
    known.set(key, memory);
    return memory;
  };
}
