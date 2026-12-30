import { textWidth } from "./names";

export type Measure = (text: string) => number;

/** Pixels of a text in the font of an element, in bold as the names of areas are. Where there is no canvas, it is a guess. */
export function measureIn(element: Element): Measure {
  const context = document.createElement("canvas").getContext("2d");
  if (!context) {
    return textWidth;
  }
  const { fontSize, fontFamily } = getComputedStyle(element);
  context.font = `600 ${fontSize} ${fontFamily}`;
  const known = new Map<string, number>();
  return (text) => {
    const width = known.get(text) ?? Math.ceil(context.measureText(text).width);
    known.set(text, width);
    return width;
  };
}
