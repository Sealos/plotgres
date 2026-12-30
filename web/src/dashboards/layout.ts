import type { Place } from "../api/types";
import { gridColumns } from "./grid";

/** Something on the grid. */
export interface Placed {
  key: string;
  place: Place;
}

export type Direction = "left" | "right" | "up" | "down";

const samePlace = (a: Place, b: Place) => a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height;

const sideBySide = (a: Place, b: Place) => a.x >= b.x + b.width || b.x >= a.x + a.width;

/** The items at other places. The same array if nothing moved. */
export function withPlaces<Item extends Placed>(
  items: readonly Item[],
  placeOf: (item: Item) => Place | undefined,
): readonly Item[] {
  const next = items.map((item) => {
    const place = placeOf(item);
    if (place === undefined || samePlace(place, item.place)) {
      return item;
    }
    return { ...item, place };
  });
  return next.some((item, index) => item !== items[index]) ? next : items;
}

/**
 * Moves everything up as far as it goes, in reading order, as react-grid-layout does
 * while someone drags. `rank` decides between items that start in the same row.
 * compact in internal/dashboards/arrange.go does the same for programs.
 */
export function arrange<Item extends Placed>(
  items: readonly Item[],
  rank: (item: Item) => number = () => 0,
): readonly Item[] {
  const inOrder = [...items].sort((a, b) => a.place.y - b.place.y || rank(a) - rank(b) || a.place.x - b.place.x);
  const done = new Map<string, Place>();
  for (const { key, place } of inOrder) {
    let y = 0;
    for (const above of done.values()) {
      if (!sideBySide(above, place)) {
        y = Math.max(y, above.y + above.height);
      }
    }
    done.set(key, { ...place, y });
  }
  return withPlaces(items, ({ key }) => done.get(key));
}

/**
 * Moves an item one step with the keyboard: a column to the side, or past the nearest
 * item above or below, because items cannot float. Returns the same array at an edge.
 */
export function moveStep<Item extends Placed>(
  items: readonly Item[],
  key: string,
  direction: Direction,
): readonly Item[] {
  const item = items.find((other) => other.key === key);
  if (item === undefined) {
    return items;
  }
  const { place } = item;
  let target: Place;
  if (direction === "left" || direction === "right") {
    const x = place.x + (direction === "left" ? -1 : 1);
    if (x < 0 || x + place.width > gridColumns) {
      return items;
    }
    target = { ...place, x };
  } else {
    const inTheWay = items.map((other) => other.place).filter((other) => other !== place && !sideBySide(other, place));
    const rows = inTheWay.map(({ y }) => y).filter((y) => (direction === "up" ? y < place.y : y > place.y));
    if (rows.length === 0) {
      return items;
    }
    target = { ...place, y: direction === "up" ? Math.max(...rows) : Math.min(...rows) };
  }
  // Down means after the item that was below, everything else before the others.
  const rank = direction === "down" ? 1 : -1;
  return arrange(
    withPlaces(items, (other) => (other.key === key ? target : undefined)),
    (other) => (other.key === key ? rank : 0),
  );
}

/** The first free place at the end of the dashboard, on the left or in the middle. */
export function freePlace(places: readonly Place[], width: number, height: number): Place {
  const end = Math.max(0, ...places.map((place) => place.y + place.height));
  for (let y = Math.max(0, end - height); y < end; y++) {
    for (let x = 0; x + width <= gridColumns; x += gridColumns / 2) {
      const place = { x, y, width, height };
      const free = places.every(
        (other) => sideBySide(place, other) || y >= other.y + other.height || y + height <= other.y,
      );
      if (free) {
        return place;
      }
    }
  }
  return { x: 0, y: end, width, height };
}
