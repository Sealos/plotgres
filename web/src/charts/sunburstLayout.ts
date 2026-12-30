import type { Measure } from "./measure";
import { textWidth } from "./names";
import type { TreeChart, TreePart } from "./treeModel";

/** A part of a ring. Angles are shares of a turn from the top on to the right. */
export interface Arc {
  part: TreePart;
  path: readonly number[];
  inner: number;
  outer: number;
  from: number;
  to: number;
  /** Its name and where it stands, if it has room. The angle is in degrees. */
  name: { x: number; y: number; turned: number } | undefined;
}

export interface SunburstLayout {
  /** The width and height of the rings. Everything in them is seen from their middle. */
  diameter: number;
  arcs: readonly Arc[];
  /** How large the letters of the total are, or undefined if the middle has no room for it. */
  total: number | undefined;
  legend: {
    /** At the right of the rings, or below them. */
    isBeside: boolean;
    /** How many rows have room, at most one for each part and the total. If some are missing, the last one says so. */
    rows: number;
  };
}

/** The height of a line in the legend. */
export const legendRow = 22;
const space = 12;
/** Smaller rings cannot be pressed any more. */
const leastRings = 120;
/** The key of a row in the legend with all of its gaps, and the least room for a name. */
const aroundRow = 42;
const leastName = 64;
const lineHeight = 14;
/** The part of the radius that the total has. */
const middle = 0.3;

/** A point on a circle, with the angle as a share of a turn. */
export function onCircle(radius: number, share: number): { x: number; y: number } {
  const angle = 2 * Math.PI * (share - 0.25);
  return { x: radius * Math.cos(angle), y: radius * Math.sin(angle) };
}

/** Where a name fits into an arc: level if that is possible, or else along the ring, or towards its middle. */
function placeName(
  width: number,
  { inner, outer, from, to }: Pick<Arc, "inner" | "outer" | "from" | "to">,
): Arc["name"] {
  const center = (from + to) / 2;
  const { x, y } = onCircle((inner + outer) / 2, center);
  const isInside = (px: number, py: number) => {
    const radius = Math.hypot(px, py);
    const share = Math.atan2(py, px) / (2 * Math.PI) + 0.25;
    const distance = share - center - Math.round(share - center);
    // Two pixels away from the edges.
    return (
      radius >= inner + 2 && radius <= outer - 2 && Math.abs(distance) <= (to - from) / 2 - 2 / (2 * Math.PI * radius)
    );
  };
  const upright = (degrees: number) => {
    const turned = ((degrees % 180) + 180) % 180;
    return turned > 90 ? turned - 180 : turned;
  };
  for (const turned of [0, upright(center * 360), upright(center * 360 + 90)]) {
    const [cos, sin] = [Math.cos((turned * Math.PI) / 180), Math.sin((turned * Math.PI) / 180)];
    const fits = [-1, -0.5, 0, 0.5, 1].every((across) =>
      [-1, 1].every((down) => {
        const [dx, dy] = [(across * width) / 2, (down * lineHeight) / 2];
        return isInside(x + dx * cos - dy * sin, y + dx * sin + dy * cos);
      }),
    );
    if (fits) {
      return { x, y, turned };
    }
  }
  return undefined;
}

/** The rings and the room for the legend. In a small card the names on the arcs go first, then rows of the legend, and then all of it. */
export function layoutSunburst(
  { parts, levels, total, format }: TreeChart,
  width: number,
  height: number,
  measure: Measure = textWidth,
  isPaper = false,
): SunburstLayout {
  const widest = (texts: readonly string[]) => Math.max(...texts.map(measure));
  const leastLegend =
    aroundRow +
    leastName +
    widest([total, ...parts.map(({ text }) => text)].map((text) => format.number(text))) +
    widest(parts.map(({ ofWhole }) => ofWhole));
  const isBeside = width >= leastRings + space + leastLegend && width >= height * 1.2;
  const lines = parts.length + 1; // With the total, if the middle has no room for it.
  const all = lines * legendRow;
  const below = Math.min(width, Math.max(height * 0.55, height - space - all));
  const canBelow = isPaper || (below >= leastRings && height - below - space >= legendRow);
  const diameter = Math.floor(
    Math.max(
      isBeside
        ? Math.min(height, width * 0.55, width - space - leastLegend)
        : canBelow
          ? below
          : Math.min(width, height),
      0,
    ),
  );
  const room = isBeside ? height : canBelow ? height - diameter - space : 0;
  const rows = isPaper ? parts.length : Math.min(Math.floor(room / legendRow), lines);

  const radius = diameter / 2;
  const hole = radius * middle;
  const thickness = (radius - hole) / levels.length;
  const arcs: Arc[] = [];
  const add = (siblings: readonly TreePart[], above: readonly number[], start: number, end: number) => {
    const whole = siblings.reduce((sum, { size }) => sum + size, 0);
    let from = start;
    for (const [index, part] of siblings.entries()) {
      const to = index === siblings.length - 1 ? end : from + (whole > 0 ? ((end - start) * part.size) / whole : 0);
      const ring = { inner: hole + part.level * thickness, outer: hole + (part.level + 1) * thickness, from, to };
      const path = [...above, index];
      arcs.push({ part, path, ...ring, name: placeName(measure(part.label), ring) });
      add(part.children, path, from, to);
      from = to;
    }
  };
  add(parts, [], 0, 1);
  const letters = [18, 15, 12].find(
    (size) => (measure(format.number(total)) * size) / 12 <= 2 * hole - 12 && size * 2 <= 2 * hole,
  );
  return { diameter, arcs, total: letters, legend: { isBeside, rows } };
}

/** The outline of an arc for SVG. */
export function outlineOf({ inner, outer, from, to }: Pick<Arc, "inner" | "outer" | "from" | "to">): string {
  const at = (radius: number, share: number) => {
    const { x, y } = onCircle(radius, share);
    return `${x.toFixed(2)} ${y.toFixed(2)}`;
  };
  // In two halves: an arc that ends where it begins, or so near that it is the same after rounding, is not drawn at all.
  const middle = (from + to) / 2;
  const curve = (radius: number, share: number, isForward: boolean) =>
    `A${radius.toFixed(2)} ${radius.toFixed(2)} 0 0 ${isForward ? "1" : "0"} ${at(radius, share)}`;
  const around = (radius: number, end: number, isForward: boolean) =>
    `${curve(radius, middle, isForward)}${curve(radius, end, isForward)}`;
  // A whole ring has no sides.
  const inwards = to - from >= 1 - 1e-9 ? `ZM${at(inner, to)}` : `L${at(inner, to)}`;
  return `M${at(outer, from)}${around(outer, to, true)}${inwards}${around(inner, from, false)}Z`;
}
