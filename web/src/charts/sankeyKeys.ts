import type { FlowLayout } from "./flowLayout";
import type { SankeyChart } from "./sankeyModel";

/** What the keyboard or the pointer is at: a node, or a flow. The keyboard comes to a flow from a node, and goes on with its other flows. */
export type SankeyPlace = { node: number } | { flow: number; of: number; side: "in" | "out" };

/** The flows at a side of a node, from top to bottom. */
export function flowsAt({ flows }: SankeyChart, layout: FlowLayout, node: number, side: "in" | "out"): number[] {
  const topOf = (index: number) => layout.flows[index]?.[side === "in" ? "toTop" : "fromTop"] ?? 0;
  return [...flows.keys()]
    .filter((index) => flows[index]?.[side === "in" ? "to" : "from"] === node)
    .sort((a, b) => topOf(a) - topOf(b));
}

/**
 * Where a key leads. Up and down go through the nodes, one layer after the other, so every node can be reached. Left and right go into
 * the flows of a node, and from there to the node at that end. Among the flows of a node, up and down go through them.
 */
export function nextSankeyPlace(
  chart: SankeyChart,
  layout: FlowLayout,
  place: SankeyPlace | undefined,
  key: string,
): SankeyPlace | undefined {
  const nodes = layout.layers.flat();
  const [first, last] = [nodes[0], nodes.at(-1)];
  if (first === undefined || last === undefined) {
    return undefined;
  }
  if (key === "Home" || (place === undefined && key !== "End")) {
    return { node: first };
  }
  if (key === "End" || place === undefined) {
    return { node: last };
  }
  const step = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
  if ("node" in place) {
    if (step !== 0) {
      return { node: nodes[nodes.indexOf(place.node) + step] ?? place.node };
    }
    const side = key === "ArrowRight" ? "out" : "in";
    const [flow] = flowsAt(chart, layout, place.node, side);
    return flow === undefined ? place : { flow, of: place.node, side };
  }
  if (step !== 0) {
    const flows = flowsAt(chart, layout, place.of, place.side);
    return { ...place, flow: flows[flows.indexOf(place.flow) + step] ?? place.flow };
  }
  const flow = chart.flows[place.flow];
  return flow === undefined ? { node: first } : { node: key === "ArrowRight" ? flow.to : flow.from };
}
