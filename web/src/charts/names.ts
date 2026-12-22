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
export const narrowestName = 44;
// The labels of the vertical axis and the margins take the rest.
export const bandOf = (labels: SeriesChart["x"], width: number) => (width - 70) / labels.length;

/** Whether names below the axis are missing, which nobody could guess. Those of dates and numbers can be. */
export const leavesOutNames = ({ xAxis, x, keepWhole }: SeriesChart, width: number) =>
  width > 0 && xAxis === "category" && !keepWhole && bandOf(x, width) < narrowestName;
