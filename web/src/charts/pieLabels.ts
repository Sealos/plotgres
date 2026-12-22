import { percentage, type PieChart, type Slice } from "./model";

/* In pixels. ECharts draws the text at the edge, and a line from there to the slice. */
export const labelFont = 12;
/** The part of the line that leaves the slice, and the shortest part that is level. */
export const line = { length: 10, length2: 6 };
export const edgeDistance = 2;
/** What ECharts leaves between the line and the text. */
const textDistance = 5;
/** A name, and the share below it. */
const labelHeight = 30;
/** Of a pie whose slices can still be compared. */
const smallestRadius = 56;

/** The part of the height, or of the width, that a pie takes. */
export const pieShare = 0.78;

/** Rather too much than too little, so that a name that is said to fit is never cut. */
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

/** What stands below the name of a slice. */
export function sliceText({ value, text }: Slice, total: number, { labels, format }: PieChart): string {
  const share = percentage(value, total, 1);
  return labels ? `${format.number(text)} (${share})` : share;
}

/**
 * The radius of a pie that has the names of all its slices beside it, uncut, in a place of
 * this size. undefined if they do not fit: then a legend has to name them.
 */
export function labelledRadius(chart: PieChart, width: number, height: number): number | undefined {
  const { slices } = chart;
  const total = slices.reduce((sum, { value }) => sum + value, 0);
  if (total === 0) {
    return undefined; // Nothing is drawn that could have a label.
  }
  let widest = 0;
  let before = 0;
  const onSide = { left: 0, right: 0 };
  for (const slice of slices) {
    const { label, value } = slice;
    widest = Math.max(widest, textWidth(label), textWidth(sliceText(slice, total, chart)));
    // They start at the top and follow each other clockwise.
    onSide[(before + value / 2) / total < 0.5 ? "right" : "left"] += 1;
    before += value;
  }
  if (Math.max(onSide.left, onSide.right) * labelHeight > height) {
    return undefined;
  }
  const beside = width / 2 - line.length - line.length2 - textDistance - edgeDistance - widest;
  const radius = Math.min((height * pieShare) / 2, beside);
  return radius < smallestRadius ? undefined : radius;
}
