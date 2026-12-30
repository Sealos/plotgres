/** A line of two texts: in both, or only in the older or the newer one. */
export interface Line {
  kind: "same" | "removed" | "added";
  text: string;
}

/** More changed lines than this are shown as one block that replaces another one. Finding the shortest way would take too long. */
const mostSteps = 1000;

/** Compares two texts line by line, with the fewest changes (E. W. Myers, An O(ND) Difference Algorithm). */
export function compareLines(before: string, after: string): readonly Line[] {
  const a = before === "" ? [] : before.split(/\r?\n/);
  const b = after === "" ? [] : after.split(/\r?\n/);
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) {
    start++;
  }
  let end = 0;
  while (end < a.length - start && end < b.length - start && a[a.length - 1 - end] === b[b.length - 1 - end]) {
    end++;
  }
  const same = (lines: readonly string[]) => lines.map((text): Line => ({ kind: "same", text }));
  return [
    ...same(a.slice(0, start)),
    ...middle(a.slice(start, a.length - end), b.slice(start, b.length - end)),
    ...same(a.slice(a.length - end)),
  ];
}

function middle(a: readonly string[], b: readonly string[]): readonly Line[] {
  const replaced = () => [
    ...a.map((text): Line => ({ kind: "removed", text })),
    ...b.map((text): Line => ({ kind: "added", text })),
  ];
  if (a.length === 0 || b.length === 0) {
    return replaced();
  }
  /** How far each diagonal got, after each number of changes. */
  const rounds: ReadonlyMap<number, number>[] = [];
  let reached: ReadonlyMap<number, number> = new Map([[1, 0]]);
  const at = (known: ReadonlyMap<number, number>, diagonal: number) => known.get(diagonal) ?? -1;
  const goesDown = (known: ReadonlyMap<number, number>, steps: number, diagonal: number) =>
    diagonal === -steps || (diagonal !== steps && at(known, diagonal - 1) < at(known, diagonal + 1));
  for (let steps = 0; steps <= Math.min(a.length + b.length, mostSteps); steps++) {
    rounds.push(reached);
    const next = new Map<number, number>();
    for (let diagonal = -steps; diagonal <= steps; diagonal += 2) {
      let x = goesDown(reached, steps, diagonal) ? at(reached, diagonal + 1) : at(reached, diagonal - 1) + 1;
      while (x < a.length && x - diagonal < b.length && a[x] === b[x - diagonal]) {
        x++;
      }
      next.set(diagonal, x);
      if (x >= a.length && x - diagonal >= b.length) {
        return walkBack(a, b, rounds, goesDown);
      }
    }
    reached = next;
  }
  return replaced();
}

function walkBack(
  a: readonly string[],
  b: readonly string[],
  rounds: readonly ReadonlyMap<number, number>[],
  goesDown: (known: ReadonlyMap<number, number>, steps: number, diagonal: number) => boolean,
): readonly Line[] {
  const lines: Line[] = [];
  let [x, y] = [a.length, b.length];
  for (let steps = rounds.length - 1; steps >= 0; steps--) {
    const known = rounds[steps] ?? new Map<number, number>();
    const diagonal = x - y;
    const from = goesDown(known, steps, diagonal) ? diagonal + 1 : diagonal - 1;
    const fromX = steps === 0 ? 0 : (known.get(from) ?? 0);
    const fromY = steps === 0 ? 0 : fromX - from;
    while (x > fromX && y > fromY) {
      x--;
      y--;
      lines.push({ kind: "same", text: a[x] ?? "" });
    }
    if (steps > 0) {
      if (x > fromX) {
        x--;
        lines.push({ kind: "removed", text: a[x] ?? "" });
      } else {
        y--;
        lines.push({ kind: "added", text: b[y] ?? "" });
      }
    }
  }
  return lines.reverse();
}

/** How many lines around a change are shown with it. */
const around = 3;

/** The changed lines with some around them. A number stands for that many lines which are left out. */
export function shorten(lines: readonly Line[]): readonly (Line | number)[] {
  const shown = new Set(
    lines.flatMap(({ kind }, index) =>
      kind === "same" ? [] : Array.from({ length: 2 * around + 1 }, (_, i) => index - around + i),
    ),
  );
  const short: (Line | number)[] = [];
  lines.forEach((line, index) => {
    // One line that is left out takes as much room as the line itself.
    const isAlone = shown.has(index - 1) && shown.has(index + 1);
    const last = short.at(-1);
    if (shown.has(index) || isAlone) {
      short.push(line);
    } else if (typeof last === "number") {
      short[short.length - 1] = last + 1;
    } else {
      short.push(1);
    }
  });
  return short;
}
