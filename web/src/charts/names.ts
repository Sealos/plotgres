import type { SeriesChart } from "./model";

/** Pixels of a name below an axis. Rather too much than too little, so that a name that is said to fit is never cut. */
export function textWidth(text: string): number {
  let width = 0;
  for (const character of text) {
    if (character > "\u024f") {
      width += 12.5; // As wide as high, such as Chinese.
    } else if (/[MWmw@%]/.test(character)) {
      width += 11.5;
    } else if (/[ijltf.,:;'|I ]/.test(character)) {
      width += 4.5;
    } else {
      width += /[A-Z\d]/.test(character) ? 8.5 : 7.2;
    }
  }
  return width;
}

/** Below this width of its place, a name is not worth cutting. Then only some are written. */
const narrowestName = 44;

/** Cuts names at this width, in the middle or at the end. */
function cutNames(names: readonly string[], width: number, inMiddle: boolean): string[] {
  const room = width - textWidth("...");
  return names.map((name) => {
    if (textWidth(name) <= width) {
      return name;
    }
    let [start, end] = ["", ""];
    for (let index = 0; index < name.length; index++) {
      const next: [string, string] =
        inMiddle && index % 2 === 1
          ? [start, (name.at(-1 - end.length) ?? "") + end]
          : [start + (name[start.length] ?? ""), end];
      if (textWidth(next.join("")) > room) {
        break;
      }
      [start, end] = next;
    }
    return `${start}...${end}`;
  });
}

/**
 * Names in a list for this width: whole ones stay, and long ones lose their end, or their middle if
 * two would look the same.
 */
export function shortNames(names: readonly string[], width: number): readonly string[] {
  const count = new Set(names).size;
  const [atEnd, inMiddle] = [cutNames(names, width, false), cutNames(names, width, true)];
  return new Set(atEnd).size < count && new Set(inMiddle).size > new Set(atEnd).size ? inMiddle : atEnd;
}

/**
 * How the names of categories are written. Names can be cut, but never so that two of them look the
 * same. Dates and numbers are wrong without their end. Room for every name, if
 * that leaves enough to read. Otherwise some are left out.
 */
export function categoryLabelSize(
  labels: SeriesChart["x"],
  width: number,
  keepWhole: boolean,
): { interval?: number; formatter?: (_: string, index: number) => string } {
  // The labels of the vertical axis and the margins take the rest.
  const band = (width - 70) / labels.length;
  const names = labels.map(String);
  const fits = (size: number) => names.every((name) => textWidth(name) <= size);
  if (keepWhole) {
    return fits(band - 6) ? { interval: 0 } : {};
  }
  const size = band >= narrowestName ? { interval: 0, width: band - 6 } : { width: 110 };
  const count = new Set(names).size;
  const cut = (inMiddle: boolean, at: number) => {
    const shorter = cutNames(names, at, inMiddle);
    return new Set(shorter).size === count
      ? { formatter: (_: string, index: number) => shorter[index] ?? "" }
      : undefined;
  };
  const all = size.interval === undefined ? {} : { interval: size.interval };
  // An end alone says little in a narrow place.
  const inPlace = cut(false, size.width) ?? (size.width >= 80 ? cut(true, size.width) : undefined);
  if (inPlace !== undefined) {
    return { ...all, ...inPlace };
  }
  return fits(180) ? {} : (cut(true, 180) ?? {});
}

/** Whether all names are dates, months or numbers as text, which follow each other. Then people can guess those between two others. */
export const areInSequence = ({ x, keepWhole }: SeriesChart) =>
  keepWhole || x.every((name) => /^\d[\d\s.:/+-]*$/.test(String(name)));

/** Whether names below the axis are missing, which nobody could guess. */
export const leavesOutNames = (chart: SeriesChart, width: number) =>
  width > 0 &&
  chart.xAxis === "category" &&
  !areInSequence(chart) &&
  categoryLabelSize(chart.x, width, false).interval !== 0;
