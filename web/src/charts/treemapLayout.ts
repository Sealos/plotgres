import type { TreeChart, TreePart } from "./treeModel";
import type { Measure } from "./measure";
import { textWidth } from "./names";

export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/**
 * Divides a rectangle by these sizes, in their order, so that the parts are as square as possible (Bruls, Huizing and van Wijk,
 * 2000). squarify in internal/pictures/treemap.go is the same, and squarifyCases.json has examples for the tests of both.
 */
export function squarify(sizes: readonly number[], box: Box): Box[] {
  const total = sizes.reduce((sum, size) => sum + size, 0);
  const scale = total > 0 ? (box.width * box.height) / total : 0;
  const boxes: Box[] = [];
  let { left, top, width, height } = box;
  for (let start = 0; start < sizes.length;) {
    const side = Math.min(width, height);
    // The furthest from a square of a strip with these areas.
    const worst = (sum: number, largest: number, smallest: number) =>
      Math.max((side * side * largest) / (sum * sum), (sum * sum) / (side * side * smallest));
    let sum = (sizes[start] ?? 0) * scale;
    let [largest, smallest] = [sum, sum];
    let end = start + 1;
    for (; end < sizes.length; end++) {
      const next = (sizes[end] ?? 0) * scale;
      const [most, least] = [Math.max(largest, next), Math.min(smallest, next)];
      if (worst(sum + next, most, least) > worst(sum, largest, smallest) * (1 + 1e-9)) {
        // Rounding decides nothing.
        break;
      }
      sum += next;
      [largest, smallest] = [most, least];
    }
    const isTall = width >= height; // The strip stands at the left, or lies at the top.
    const depth = side > 0 ? Math.min(sum / side, isTall ? width : height) : 0;
    let at = isTall ? top : left;
    for (const size of sizes.slice(start, end)) {
      const length = sum > 0 ? (side * size * scale) / sum : 0;
      boxes.push(
        isTall ? { left, top: at, width: depth, height: length } : { left: at, top, width: length, height: depth },
      );
      at += length;
    }
    if (isTall) {
      left += depth;
      width -= depth;
    } else {
      top += depth;
      height -= depth;
    }
    start = end;
  }
  return boxes;
}

/** Between two areas. Whole pixels, because half of one is a blurred line. */
const gap = 2;
const headingHeight = 20;
const lineHeight = 16;
const padding = 5;

export interface DrawnPart {
  part: TreePart;
  path: readonly number[];
  box: Box;
  /** Whether it is the name above the parts of a block. */
  isHeading: boolean;
  /** Its name in lines. Empty where it has no room. */
  lines: readonly string[];
  /** Whether the whole name can be read. That of a heading can be cut. */
  isNamed: boolean;
  /** Whether its value has room too. */
  hasValue: boolean;
}

/** A name in lines that fit, or none at all: half of a name can be another one. */
export function wrapped(name: string, width: number, most: number, measure: Measure = textWidth): readonly string[] {
  const lines: string[] = [];
  for (const word of name.split(/\s+/).filter((each) => each !== "")) {
    const last = lines.at(-1);
    if (last !== undefined && measure(`${last} ${word}`) <= width) {
      lines[lines.length - 1] = `${last} ${word}`;
    } else if (measure(word) <= width && lines.length < most) {
      lines.push(word);
    } else {
      return [];
    }
  }
  return lines;
}

/** Leaves a gap between neighbours, and none at the edge of the drawing. An area smaller than the gap still gets a pixel inside. */
function divided(parts: readonly TreePart[], { left, top, width, height }: Box, between: number): Box[] {
  const half = between / 2;
  return squarify(
    parts.map(({ size }) => size),
    { left: left - half, top: top - half, width: width + between, height: height + between },
  ).map((box) => {
    const x = Math.max(Math.min(Math.round(box.left + half), Math.floor(left + width) - 1), left);
    const y = Math.max(Math.min(Math.round(box.top + half), Math.floor(top + height) - 1), top);
    return {
      left: x,
      top: y,
      width: Math.max(Math.round(box.left + box.width - half) - x, 1),
      height: Math.max(Math.round(box.top + box.height - half) - y, 1),
    };
  });
}

/**
 * Where everything is in a drawing of this size. In a small one, the values go first and then the names. A
 * block keeps its heading as long as there is room for a part below it.
 */
export function layoutTreemap(
  { parts, levels, format }: TreeChart,
  width: number,
  height: number,
  measure: Measure = textWidth,
): DrawnPart[] {
  const leaf = (part: TreePart, path: readonly number[], box: Box): DrawnPart => {
    const [across, down] = [box.width - 2 * padding, box.height - 2 * padding];
    const lines = wrapped(part.label, across, Math.floor(down / lineHeight), measure);
    return {
      part,
      path,
      box,
      isHeading: false,
      lines,
      isNamed: lines.length > 0,
      hasValue:
        lines.length > 0 && (lines.length + 1) * lineHeight <= down && measure(format.number(part.text)) <= across,
    };
  };
  const isNested = levels.length > 1;
  const boxes = divided(parts, { left: 0, top: 0, width, height }, isNested ? 2 * gap : gap);
  return parts.flatMap((part, index) => {
    const box = boxes[index] ?? { left: 0, top: 0, width: 0, height: 0 };
    if (part.children.length === 0) {
      return [leaf(part, [index], box)];
    }
    const hasHeading = box.height >= 2 * headingHeight && box.width >= 36;
    const inner = hasHeading
      ? { ...box, top: box.top + headingHeight + gap, height: box.height - headingHeight - gap }
      : box;
    const inside = divided(part.children, inner, gap);
    return [
      ...(hasHeading
        ? [
            {
              part,
              path: [index],
              box: { ...box, height: headingHeight },
              isHeading: true,
              lines: [part.label],
              isNamed: measure(part.label) + 2 * padding <= box.width,
              hasValue: measure(`${part.label} ${format.number(part.text)}`) + 2 * padding + 8 <= box.width,
            },
          ]
        : []),
      ...part.children.map((child, at) => leaf(child, [index, at], inside[at] ?? inner)),
    ];
  });
}
