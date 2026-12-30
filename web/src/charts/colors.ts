/** A place in the palette, `--chart-1` to `--chart-8`. */
export type ColorSlot = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;
export const colorSlots: readonly ColorSlot[] = [1, 2, 3, 4, 5, 6, 7, 8];

export const colorNames: Record<ColorSlot, string> = {
  1: "Blue",
  2: "Teal",
  3: "Gold",
  4: "Violet",
  5: "Pink",
  6: "Green",
  7: "Lime",
  8: "Red",
};

/**
 * Colours that look alike to people with a colour vision deficiency, in one theme at least.
 * tokens.test.ts compares this with the palette. Colours that follow each other are never here.
 */
export const alike: readonly (readonly [ColorSlot, ColorSlot])[] = [
  [3, 7],
  [6, 8],
];
const lookAlike = (a: ColorSlot, b: ColorSlot) =>
  alike.some(([one, other]) => (a === one && b === other) || (a === other && b === one));

/** This many colours can all be told apart. With more of them, only neighbours can. */
const allDistinct = 4;

/** A number that is always the same for a name. */
function hash(name: string): number {
  let value = 0x811c9dc5; // FNV-1a
  for (let index = 0; index < name.length; index++) {
    value = Math.imul(value ^ name.charCodeAt(index), 0x01000193) >>> 0;
  }
  return (value ^ (value >>> 15)) >>> 0;
}

/**
 * A colour for each name. A name decides its own colour, not its rank, so it has the same one
 * in other charts and after a refresh. Only if two names want the same colour, or ones that
 * look alike, does one of them get another.
 *
 * `names` are different from each other, at most eight, and in the order in which they are
 * drawn. `known` remembers what was given before, so that the names that stay after filtering keep their colours, and is added to.
 */
export function assignColors(names: readonly string[], known = new Map<string, ColorSlot>()): ColorSlot[] {
  const given: (ColorSlot | undefined)[] = names.map(() => undefined);
  const taken = new Set(given);
  for (const [index, name] of names.entries()) {
    const before = known.get(name);
    if (given[index] === undefined && before !== undefined && !taken.has(before)) {
      given[index] = before;
      taken.add(before);
    }
  }
  // In an order that does not depend on the result.
  const open = names.flatMap((_, index) => (given[index] === undefined ? [index] : []));
  open.sort((a, b) => ((names[a] ?? "") < (names[b] ?? "") ? -1 : 1));

  const fits = (slot: ColorSlot, index: number) =>
    given.every(
      (other, place) =>
        other === undefined || !lookAlike(slot, other) || (names.length > allDistinct && Math.abs(place - index) > 1),
    );
  /** Tries the colours from the preferred one on, and goes back when nothing is left for the others. */
  const assign = (position: number, strict: boolean): boolean => {
    const index = open[position];
    if (index === undefined) {
      return true;
    }
    const preferred = hash(names[index] ?? "") % colorSlots.length;
    for (let step = 0; step < colorSlots.length; step++) {
      const slot = colorSlots[(preferred + step) % colorSlots.length] ?? 1;
      if (!given.includes(slot) && (!strict || fits(slot, index))) {
        given[index] = slot;
        if (assign(position + 1, strict)) {
          return true;
        }
        given[index] = undefined;
      }
    }
    return false;
  };
  // Those that were known can make both impossible.
  if (!assign(0, true) && !assign(0, false)) {
    for (const index of open) {
      given[index] = colorSlots[hash(names[index] ?? "") % colorSlots.length];
    }
  }
  return names.map((name, index) => {
    const slot = given[index] ?? 1;
    known.set(name, slot);
    return slot;
  });
}

/**
 * A colour for each column, in the order of the palette: blue first. `chosen` has the colours that
 * a person chose, by the place of the column. The others leave them out.
 */
export function colorsInOrder(chosen: readonly (ColorSlot | undefined)[]): ColorSlot[] {
  const free = colorSlots.filter((slot) => !chosen.includes(slot)).values();
  return chosen.map((slot) => slot ?? free.next().value ?? 1);
}
