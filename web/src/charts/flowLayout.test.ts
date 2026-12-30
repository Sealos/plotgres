import { expect, it } from "vitest";

import { type Flow, flowsBack, layersOf, orderNodes, placeFlows } from "./flowLayout";

// internal/pictures/flows_test.go has the same rules for the pictures in emails.

const gap = 4;
const near = 1e-6;

/** Places the flows, and returns what breaks a rule. */
function broken(count: number, flows: readonly Flow[]): string[] {
  const back = flowsBack(count, flows);
  const layers = orderNodes(count, flows, back);
  const height = Math.max(...layers.map(({ length }) => length)) * 2 * gap + 100;
  const { nodes, flows: placed } = placeFlows(count, flows, back, height, gap, layers);
  const problems: string[] = [];
  for (const layer of layers) {
    let end = -gap;
    for (const node of layer) {
      const { top = NaN, height: own = NaN } = nodes[node] ?? {};
      if (!(top >= end + gap - near)) {
        problems.push(`node ${String(node)} is too close to the one above`);
      }
      end = top + own;
    }
    if (!(end <= height + near)) {
      problems.push("a layer is too high");
    }
  }
  const [incoming, outgoing] = [nodes.map(() => 0), nodes.map(() => 0)];
  for (const [index, { from, to }] of flows.entries()) {
    const [start, end, flow] = [nodes[from], nodes[to], placed[index]];
    if (start === undefined || end === undefined || flow === undefined) {
      problems.push(`flow ${String(index)} is missing`);
      continue;
    }
    if (!back.has(index) && start.layer >= end.layer) {
      problems.push(`flow ${String(index)} does not lead to a later layer`);
    }
    for (const [top, node] of [
      [flow.fromTop, start],
      [flow.toTop, end],
    ] as const) {
      if (!(top >= node.top - near && top + flow.height <= node.top + node.height + near)) {
        problems.push(`flow ${String(index)} is not within its node`);
      }
    }
    outgoing[from] = (outgoing[from] ?? 0) + flow.height;
    incoming[to] = (incoming[to] ?? 0) + flow.height;
  }
  for (const [node, { height: own }] of nodes.entries()) {
    if (!(Math.abs(Math.max(incoming[node] ?? 0, outgoing[node] ?? 0) - own) < near)) {
      problems.push(`the flows of node ${String(node)} do not add up`);
    }
  }
  return problems;
}

/** Numbers from 0 to 1 that are the same in every run. */
function randomly(seed: number) {
  let state = seed;
  return () => {
    state = (Math.imul(state, 1_664_525) + 1_013_904_223) >>> 0;
    return state / 2 ** 32;
  };
}

const chain = Array.from({ length: 999 }, (_, index): Flow => ({ from: index, to: index + 1, value: 1 + (index % 7) }));
const complete = Array.from({ length: 14 * 14 }, (_, index): Flow => ({
  from: Math.floor(index / 14),
  to: index % 14,
  value: 1 + index,
})).filter(({ from, to }) => from !== to);

it("places one flow, two that lead to each other, and one that leads to itself", () => {
  expect(broken(2, [{ from: 0, to: 1, value: 5 }])).toEqual([]);
  const mutual = [
    { from: 0, to: 1, value: 5 },
    { from: 1, to: 0, value: 2 },
  ];
  expect([...flowsBack(2, mutual)]).toEqual([1]);
  expect(broken(2, mutual)).toEqual([]);
  const self = [
    { from: 0, to: 0, value: 1 },
    { from: 0, to: 1, value: 1 },
  ];
  expect([...flowsBack(2, self)]).toEqual([0]);
  expect(broken(2, self)).toEqual([]);
});

it("places flows that are almost nothing, and enormous ones", () => {
  for (const size of [1e-310, 1e308]) {
    expect(
      broken(3, [
        { from: 0, to: 1, value: size },
        { from: 1, to: 2, value: size },
        { from: 0, to: 2, value: size },
      ]),
    ).toEqual([]);
  }
});

it("places a chain of 1,000 nodes, also if it is a circle", () => {
  expect(Math.max(...layersOf(1000, chain, new Set()))).toBe(999);
  expect(broken(1000, chain)).toEqual([]);
  const circle = [...chain, { from: 999, to: 0, value: 1 }];
  expect(flowsBack(1000, circle).size).toBe(1);
  expect(broken(1000, circle)).toEqual([]);
});

it("places a graph in which everything is connected with everything", () => {
  expect(flowsBack(14, complete).size).toBe((14 * 13) / 2);
  expect(broken(14, complete)).toEqual([]);
});

it("places 1,000 random flows, always in the same way", () => {
  for (let seed = 1; seed <= 20; seed++) {
    const next = randomly(seed);
    const flows = Array.from({ length: 1000 }, (): Flow => ({
      from: Math.floor(next() * 80),
      to: Math.floor(next() * 80),
      value: next() * 1000 + 0.001,
    }));
    expect(broken(80, flows)).toEqual([]);
    expect(orderNodes(80, flows, flowsBack(80, flows))).toEqual(orderNodes(80, flows, flowsBack(80, flows)));
  }
});

it("orders the nodes so that flows do not cross if they need not", () => {
  const flows = [
    { from: 0, to: 3, value: 3 },
    { from: 1, to: 2, value: 2 },
  ];
  expect(orderNodes(4, flows, new Set())).toEqual([
    [0, 1],
    [3, 2],
  ]);
});
