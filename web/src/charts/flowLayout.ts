/*
 * Where the parts of a Sankey diagram go. It only knows numbers: nodes are 0 to `count` - 1, and flows lead from one to
 * another. sankey.go in internal/pictures is the same for emails, and pictureCases.json has examples that the tests of both check. So
 * every step here has a fixed number of rounds, sorts are stable, and nothing waits for a result to settle.
 */

export interface Flow {
  from: number;
  to: number;
  /** Above zero. */
  value: number;
}

/**
 * The flows that close a circle, by their place in `flows`. Without them, no path comes back to where it began. The search starts where
 * nothing flows in, and follows the flows in their order, so with the largest first it is mostly the small ones that count as going back.
 */
export function flowsBack(count: number, flows: readonly Flow[]): Set<number> {
  const leaving: number[][] = Array.from({ length: count }, () => []);
  const hasInflow = Array.from({ length: count }, () => false);
  for (const [index, { from, to }] of flows.entries()) {
    leaving[from]?.push(index);
    hasInflow[to] = true;
  }
  const back = new Set<number>();
  const states: ("new" | "open" | "done")[] = Array.from({ length: count }, () => "new");
  const nodes = [...hasInflow.keys()];
  for (const start of [
    ...nodes.filter((node) => hasInflow[node] === false),
    ...nodes.filter((node) => hasInflow[node] === true),
  ]) {
    if (states[start] !== "new") {
      continue;
    }
    states[start] = "open";
    // A stack instead of a recursion, which a long chain would make too deep.
    const path = [{ node: start, next: 0 }];
    for (let top = path.at(-1); top !== undefined; top = path.at(-1)) {
      const index = leaving[top.node]?.[top.next++];
      if (index === undefined) {
        states[top.node] = "done";
        path.pop();
        continue;
      }
      const to = flows[index]?.to ?? 0;
      if (states[to] === "open") {
        back.add(index);
      } else if (states[to] === "new") {
        states[to] = "open";
        path.push({ node: to, next: 0 });
      }
    }
  }
  return back;
}

/** The layer of each node: how many flows the longest path to it has. */
export function layersOf(count: number, flows: readonly Flow[], back: ReadonlySet<number>): number[] {
  const layers = Array.from({ length: count }, () => 0);
  const missing = Array.from({ length: count }, () => 0);
  const next: number[][] = Array.from({ length: count }, () => []);
  for (const [index, { from, to }] of flows.entries()) {
    if (!back.has(index)) {
      missing[to] = (missing[to] ?? 0) + 1;
      next[from]?.push(to);
    }
  }
  const ready = [...missing.keys()].filter((node) => missing[node] === 0);
  // The list grows while it is read. Each node gets there once.
  for (const node of ready) {
    for (const to of next[node] ?? []) {
      layers[to] = Math.max(layers[to] ?? 0, (layers[node] ?? 0) + 1);
      missing[to] = (missing[to] ?? 0) - 1;
      if (missing[to] === 0) {
        ready.push(to);
      }
    }
  }
  return layers;
}

const orderRounds = 8;
const placeRounds = 6;

/** What is connected with a node on one side, without the flows that go back. */
type Neighbours = readonly (readonly { node: number; value: number }[])[];

function neighboursOf(
  count: number,
  flows: readonly Flow[],
  back: ReadonlySet<number>,
): { before: Neighbours; after: Neighbours } {
  const before: { node: number; value: number }[][] = Array.from({ length: count }, () => []);
  const after: { node: number; value: number }[][] = Array.from({ length: count }, () => []);
  for (const [index, { from, to, value }] of flows.entries()) {
    if (!back.has(index)) {
      before[to]?.push({ node: from, value });
      after[from]?.push({ node: to, value });
    }
  }
  return { before, after };
}

/** The average of the neighbours by the size of their flows, or `own` without any. */
function middleOf(neighbours: Neighbours[number] | undefined, at: readonly number[], own: number): number {
  let [sum, total] = [0, 0];
  for (const { node, value } of neighbours ?? []) {
    sum += value * (at[node] ?? 0);
    total += value;
  }
  return total > 0 ? sum / total : own;
}

/** The layers in turn, from the second one to the last, or back from the last but one. */
const inTurn = (layers: readonly number[][], isForward: boolean) =>
  isForward ? layers.slice(1) : layers.slice(0, -1).reverse();

/** The nodes of each layer from top to bottom, so that connected ones are at a similar height and few flows cross. */
export function orderNodes(count: number, flows: readonly Flow[], back: ReadonlySet<number>): number[][] {
  const layers: number[][] = [];
  for (const [node, layer] of layersOf(count, flows, back).entries()) {
    (layers[layer] ??= []).push(node);
  }
  const { before, after } = neighboursOf(count, flows, back);
  const at = Array.from({ length: count }, () => 0);
  const note = (layer: readonly number[]) => {
    for (const [index, node] of layer.entries()) {
      at[node] = (index + 0.5) / layer.length;
    }
  };
  layers.forEach(note);
  for (let round = 0; round < orderRounds; round++) {
    for (const layer of inTurn(layers, round % 2 === 0)) {
      // Rounded, so that the last digits of a sum never decide.
      const ranks = new Map(
        layer.map((node) => [
          node,
          Math.round(middleOf((round % 2 === 0 ? before : after)[node], at, at[node] ?? 0) * 1e6),
        ]),
      );
      layer.sort((a, b) => (ranks.get(a) ?? 0) - (ranks.get(b) ?? 0));
      note(layer);
    }
  }
  return layers;
}

export interface PlacedNode {
  layer: number;
  top: number;
  height: number;
}
/** Where a flow leaves one node and arrives at another: its upper edge at both. */
export interface PlacedFlow {
  fromTop: number;
  toTop: number;
  height: number;
}
export interface FlowLayout {
  layers: readonly (readonly number[])[];
  nodes: readonly PlacedNode[];
  flows: readonly PlacedFlow[];
}

/** How large a node is: what flows in or what flows out, whichever is more. */
export function sizesOf(count: number, flows: readonly Flow[]): number[] {
  const [incoming, outgoing] = [Array.from({ length: count }, () => 0), Array.from({ length: count }, () => 0)];
  for (const { from, to, value } of flows) {
    outgoing[from] = (outgoing[from] ?? 0) + value;
    incoming[to] = (incoming[to] ?? 0) + value;
  }
  return incoming.map((value, node) => Math.max(value, outgoing[node] ?? 0));
}

/** How high a drawing has to be for the fullest layer, if each node needs this much on average. */
export const heightFor = (layers: readonly (readonly number[])[], room: number) =>
  Math.max(...layers.map(({ length }) => length)) * room;

/** The flows with values up to 1, so that a height divided by them is a number even where all of them are tiny. */
function upToOne(flows: readonly Flow[]): readonly Flow[] {
  const largest = flows.reduce((most, { value }) => Math.max(most, value), 0);
  return largest > 0 ? flows.map((flow) => ({ ...flow, value: flow.value / largest })) : flows;
}

/** Places everything between 0 and `height`, with at least `gap` between two nodes of a layer. `height` has to be more than all gaps of a layer. */
export function placeFlows(
  count: number,
  given: readonly Flow[],
  back: ReadonlySet<number>,
  height: number,
  gap: number,
  layers = orderNodes(count, given, back),
): FlowLayout {
  const flows = upToOne(given);
  const sizes = sizesOf(count, flows);
  const sumOf = (layer: readonly number[]) => layer.reduce((sum, node) => sum + (sizes[node] ?? 0), 0);
  const scale = Math.max(Math.min(...layers.map((layer) => (height - (layer.length - 1) * gap) / sumOf(layer))), 0);
  const heights = sizes.map((size) => size * scale);
  const middles = Array.from({ length: count }, () => 0);
  /** Moves the nodes of a layer to where they want to be, as far as their order, the gap and the ends allow it. */
  const settle = (layer: readonly number[], wanted: readonly number[]) => {
    const tops: number[] = [];
    let end = 0;
    for (const [index, node] of layer.entries()) {
      const top = Math.max((wanted[index] ?? 0) - (heights[node] ?? 0) / 2, end);
      tops.push(top);
      end = top + (heights[node] ?? 0) + gap;
    }
    let limit = height;
    for (let index = layer.length - 1; index >= 0; index--) {
      const own = heights[layer[index] ?? 0] ?? 0;
      const top = Math.min(tops[index] ?? 0, limit - own);
      middles[layer[index] ?? 0] = top + own / 2;
      limit = top - gap;
    }
  };
  for (const layer of layers) {
    let top = (height - sumOf(layer) * scale - (layer.length - 1) * gap) / 2;
    settle(
      layer,
      layer.map((node) => {
        const middle = top + (heights[node] ?? 0) / 2;
        top += (heights[node] ?? 0) + gap;
        return middle;
      }),
    );
  }
  const { before, after } = neighboursOf(count, flows, back);
  for (let round = 0; round < placeRounds; round++) {
    for (const layer of inTurn(layers, round % 2 === 0)) {
      settle(
        layer,
        layer.map((node) => middleOf((round % 2 === 0 ? before : after)[node], middles, middles[node] ?? 0)),
      );
    }
  }
  const nodes: PlacedNode[] = middles.map((middle, node) => ({
    layer: 0,
    top: middle - (heights[node] ?? 0) / 2,
    height: heights[node] ?? 0,
  }));
  for (const [layer, members] of layers.entries()) {
    for (const node of members) {
      const placed = nodes[node];
      if (placed !== undefined) {
        placed.layer = layer;
      }
    }
  }
  return { layers, nodes, flows: placeEnds(flows, back, nodes, middles, scale) };
}

/** The flows at each side of a node are below each other, in the order of where they go. Those that go back are the lowest. */
function placeEnds(
  flows: readonly Flow[],
  back: ReadonlySet<number>,
  nodes: readonly PlacedNode[],
  middles: readonly number[],
  scale: number,
): PlacedFlow[] {
  const placed = flows.map(({ value }) => ({ fromTop: 0, toTop: 0, height: value * scale }));
  const stack = (own: "from" | "to", other: "from" | "to", end: "fromTop" | "toTop") => {
    const used = nodes.map(({ top }) => top);
    const order = [...flows.keys()].sort(
      (a, b) =>
        Number(back.has(a)) - Number(back.has(b)) ||
        (middles[flows[a]?.[other] ?? 0] ?? 0) - (middles[flows[b]?.[other] ?? 0] ?? 0),
    );
    for (const index of order) {
      const [flow, node] = [placed[index], flows[index]?.[own] ?? 0];
      if (flow !== undefined) {
        flow[end] = used[node] ?? 0;
        used[node] = flow[end] + flow.height;
      }
    }
  };
  stack("from", "to", "fromTop");
  stack("to", "from", "toTop");
  return placed;
}
