import type { TreePart } from "./treeModel";

/** How much of its colour a part keeps on each level, in percent. The rest is the ground. tokens.test.ts checks that texts can be read on all of them. */
export const tints: readonly number[] = [100, 45, 30, 18];

/** The deeper levels are lighter steps of the same colour, or darker ones in the dark. */
export const tintOf = (color: TreePart["color"], level: number) =>
  level === 0
    ? `var(--chart-${String(color)})`
    : `color-mix(in srgb, var(--chart-${String(color)}) ${String(tints[level] ?? tints.at(-1))}%, var(--chart-ground))`;

/** The colour of a text on it. */
export const inkOf = (color: TreePart["color"], level: number) =>
  level === 0 ? `var(--chart-on-${String(color)})` : "var(--chart-ink)";
