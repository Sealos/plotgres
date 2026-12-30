import { type KeyboardEvent, type PointerEvent, use, useLayoutEffect, useMemo, useRef, useState } from "react";

import { type FlowLayout, heightFor, orderNodes, placeFlows } from "./flowLayout";
import { PaperContext } from "./paper";
import { type ChartPart, PartContext, pointBelow, type ScreenPoint } from "./part";
import styles from "./Sankey.module.css";
import { nextSankeyPlace, type SankeyPlace } from "./sankeyKeys";
import type { SankeyChart, SankeyFlow } from "./sankeyModel";
import { type Size, sizeOf, watchSize } from "./watchSize";

const nodeWidth = 10;
/** Between two nodes, so that their names never meet. */
const gap = 16;
/** What a node needs on average, with the gap. */
const nodeRoom = 28;
/** Above and below everything, for the names of thin nodes. */
const edge = 8;
/** The last two layers have their names between them, so there is half as much room again. */
const lastStep = 1.5;

const plural = (count: number, one: string) => `${count.toLocaleString("en")} ${one}${count === 1 ? "" : "s"}`;

/** What the diagram is, for people who do not see it. */
const describe = ({ label, fromLabel, toLabel, nodes, flows }: SankeyChart) =>
  `Sankey diagram of ${label}, from ${fromLabel} to ${toLabel}, with ${plural(nodes.length, "name")} and ${plural(flows.length, "flow")}`;

function wordsOf(chart: SankeyChart, place: SankeyPlace): { title: string; value: string; more: string } {
  if ("node" in place) {
    const count = (end: "from" | "to") => chart.flows.filter((flow) => flow[end] === place.node).length;
    const { label = "", text = "" } = chart.nodes[place.node] ?? {};
    return {
      title: label,
      value: chart.format.number(text),
      more: `${plural(count("to"), "flow")} in, ${plural(count("from"), "flow")} out`,
    };
  }
  const flow = chart.flows[place.flow];
  return {
    title: flow?.part.label ?? "",
    value: chart.format.number(flow?.text ?? ""),
    more: flow === undefined ? "" : sharesOf(chart, flow),
  };
}

/** "40% of A" */
const sharesOf = ({ nodes }: SankeyChart, { from, share, isBack }: SankeyFlow) =>
  [...(share === undefined ? [] : [`${share} of ${nodes[from]?.label ?? ""}`]), ...(isBack ? ["goes back"] : [])].join(
    ", ",
  );

/** The drawing where it can be read, and otherwise the flows as a list with bars. */
export function Sankey({ chart }: { chart: SankeyChart }) {
  const paper = use(PaperContext);
  const frame = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size>();
  const paperHeight = paper?.height;
  useLayoutEffect(() => {
    const element = frame.current;
    if (element === null) {
      return;
    }
    if (paperHeight !== undefined) {
      setSize({ width: element.clientWidth, height: paperHeight });
      return;
    }
    const measure = () => {
      setSize((before) => sizeOf(element, before));
    };
    measure();
    return watchSize(element, measure);
  }, [paperHeight]);
  const back = useMemo(() => new Set(chart.flows.flatMap(({ isBack }, index) => (isBack ? [index] : []))), [chart]);
  const layers = useMemo(() => orderNodes(chart.nodes.length, chart.flows, back), [chart, back]);
  return (
    <div ref={frame} className={styles.frame}>
      {size !== undefined &&
        (fitsDrawing(layers.length, size) ? (
          <Diagram chart={chart} back={back} layers={layers} size={size} />
        ) : (
          <FlowList chart={chart} />
        ))}
    </div>
  );
}

/** Whether the names between the layers have room for a few letters. */
export const fitsDrawing = (layers: number, { width, height }: Size) =>
  width >= 300 && height >= 130 && width / (layers - 2 + lastStep) >= 110;

interface DiagramProps {
  chart: SankeyChart;
  back: ReadonlySet<number>;
  layers: number[][];
  size: Size;
}

/** The place of every layer, and the paths of the flows. */
function shapesOf(chart: SankeyChart, back: ReadonlySet<number>, layers: number[][], { width, height }: Size) {
  // Those that go back run below everything else, and need room beside the first and the last layer.
  const lanes = Math.min(back.size * 6, 60);
  const below = back.size > 0 ? lanes + 12 : 0;
  const side = back.size > 0 ? 22 : 1;
  const inner = Math.max(height - below - 2 * edge, heightFor(layers, nodeRoom));
  const placed = placeFlows(chart.nodes.length, chart.flows, back, inner, gap, layers);
  const layout: FlowLayout = {
    ...placed,
    nodes: placed.nodes.map((node) => ({ ...node, top: node.top + edge })),
    flows: placed.flows.map((flow) => ({ ...flow, fromTop: flow.fromTop + edge, toTop: flow.toTop + edge })),
  };
  const room = width - 2 * side - nodeWidth;
  const step = room / (layers.length - 2 + lastStep);
  const last = layers.length - 1;
  const leftOf = (layer: number) => side + (layer === last ? room : step * layer);
  let lane = 0;
  const paths = chart.flows.map(({ from, to }, index) => {
    const flow = layout.flows[index] ?? { fromTop: 0, toTop: 0, height: 0 };
    const [start, end] = [leftOf(layout.nodes[from]?.layer ?? 0) + nodeWidth, leftOf(layout.nodes[to]?.layer ?? 0)];
    // One that is thinner than a line would not be seen.
    const thick = Math.max(flow.height, 1);
    if (!back.has(index)) {
      const middle = (start + end) / 2;
      const [a, b] = [flow.fromTop, flow.toTop];
      return `M${coordinates(start, a)}C${coordinates(middle, a, middle, b, end, b)}V${coordinates(b + thick)}C${coordinates(middle, b + thick, middle, a + thick, start, a + thick)}Z`;
    }
    const [a, b] = [flow.fromTop + flow.height / 2, flow.toTop + flow.height / 2];
    const [right, left] = [start + 9 + (lane % 4) * 3, end - 9 - (lane % 4) * 3];
    const bottom = edge + inner + 8 + (lanes / back.size) * (lane + 0.5);
    lane += 1;
    return (
      `M${coordinates(start, a)}H${coordinates(right - 4)}Q${coordinates(right, a, right, a + 4)}V${coordinates(bottom - 4)}Q${coordinates(right, bottom, right - 4, bottom)}` +
      `H${coordinates(left + 4)}Q${coordinates(left, bottom, left, bottom - 4)}V${coordinates(b + 4)}Q${coordinates(left, b, left + 4, b)}H${coordinates(end)}`
    );
  });
  const labelRoom = (layer: number) =>
    layer >= last - 1 ? (step * lastStep - nodeWidth) / 2 - 8 : step - nodeWidth - 12;
  return { layout, paths, leftOf, labelRoom, last, height: inner + below + 2 * edge };
}

const coordinates = (...numbers: readonly number[]) => numbers.map((number) => number.toFixed(2)).join(" ");

const boxAt = (left: number, top: number, width: number, height: number) =>
  `M${coordinates(left, top)}H${coordinates(left + width)}V${coordinates(top + height)}H${coordinates(left)}Z`;

function Diagram({ chart, back, layers, size }: DiagramProps) {
  const { nodes, flows, format } = chart;
  const handler = use(PartContext);
  const isPaper = use(PaperContext) !== undefined;
  const shapes = useMemo(() => shapesOf(chart, back, layers, size), [chart, back, layers, size]);
  const { layout, paths, leftOf, labelRoom, last, height } = shapes;
  const area = useRef<HTMLDivElement>(null);
  const [reached, setReached] = useState<{ chart: SankeyChart; place: SankeyPlace; isLow: boolean }>();
  const [pointed, setPointed] = useState<{ place: SankeyPlace; x: number; y: number; isLow: boolean }>();
  const [hasFocus, setHasFocus] = useState(false);
  const current = reached?.chart === chart ? reached.place : undefined;
  const active = pointed?.place ?? (hasFocus ? current : undefined);
  const partOf = (place: SankeyPlace): ChartPart | undefined =>
    "node" in place ? nodes[place.node]?.part : flows[place.flow]?.part;
  const choose = (place: SankeyPlace, at: ScreenPoint) => {
    const part = partOf(place);
    if (part !== undefined && handler !== undefined) {
      setPointed(undefined);
      handler.choose(part, at);
    }
  };
  const isOn = (index: number) => {
    const flow = flows[index];
    return (
      active !== undefined &&
      flow !== undefined &&
      ("node" in active ? flow.from === active.node || flow.to === active.node : active.flow === index)
    );
  };
  const isNodeOn = (index: number) => {
    if (active === undefined) {
      return false;
    }
    const flow = "node" in active ? undefined : flows[active.flow];
    return "node" in active ? active.node === index : flow?.from === index || flow?.to === index;
  };
  /** Where a tooltip or a menu belongs that no pointer has a place for. */
  const middleOf = (place: SankeyPlace) => {
    const node =
      layout.nodes["node" in place ? place.node : (flows[place.flow]?.[place.side === "out" ? "from" : "to"] ?? 0)];
    const flow = "node" in place ? undefined : layout.flows[place.flow];
    const top =
      flow === undefined || !("flow" in place)
        ? (node?.top ?? 0) + (node?.height ?? 0) / 2
        : (place.side === "out" ? flow.fromTop : flow.toTop) + flow.height / 2;
    return { x: leftOf(node?.layer ?? 0) + nodeWidth / 2, y: top };
  };
  /** Whether that is in the lower half of what can be seen. A tooltip has room above it then. */
  const isLowAt = (y: number) => area.current !== null && y - area.current.scrollTop > area.current.clientHeight / 2;
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    if (["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) {
      event.preventDefault();
      const next = nextSankeyPlace(chart, layout, current, event.key);
      setPointed(undefined);
      if (next !== undefined && area.current !== null) {
        const { scrollTop, clientHeight } = area.current;
        const { y } = middleOf(next);
        if (y < scrollTop + 20 || y > scrollTop + clientHeight - 20) {
          area.current.scrollTop = y - clientHeight / 2;
        }
        setReached({ chart, place: next, isLow: isLowAt(y) });
      }
    } else if ((event.key === "Enter" || event.key === " ") && current !== undefined) {
      event.preventDefault();
      const { left, top } = event.currentTarget.getBoundingClientRect();
      const { x, y } = middleOf(current);
      choose(current, { x: left + x, y: top + y - event.currentTarget.scrollTop });
    }
  };
  const pointerAt = (place: SankeyPlace) => (event: PointerEvent) => {
    const box = area.current?.getBoundingClientRect();
    if (box !== undefined) {
      const y = event.clientY - box.top + (area.current?.scrollTop ?? 0);
      setPointed({ place, x: event.clientX - box.left, y, isLow: isLowAt(y) });
    }
  };
  const mark = (place: SankeyPlace) =>
    isPaper
      ? {}
      : {
          onPointerMove: pointerAt(place),
          onPointerLeave: () => {
            setPointed(undefined);
          },
          onClick: (event: { clientX: number; clientY: number }) => {
            choose(place, { x: event.clientX, y: event.clientY });
          },
          "data-part": (handler !== undefined && partOf(place) !== undefined) || undefined,
        };
  const colorOf = (node: number) => `var(--chart-${String(nodes[node]?.color ?? "other")})`;
  const tip =
    active === undefined
      ? undefined
      : { ...wordsOf(chart, active), at: pointed ?? { ...middleOf(active), isLow: reached?.isLow === true } };

  const drawing = (
    <div className={styles.drawing} style={{ height }} role="img" aria-label={`${describe(chart)}.`}>
      <svg
        width={size.width}
        height={height}
        viewBox={`0 0 ${String(size.width)} ${String(height)}`}
        data-active={active !== undefined || undefined}
      >
        {[...flows.entries()]
          .sort(([a], [b]) => Number(back.has(b)) - Number(back.has(a)))
          .map(([index, { from, to, isBack }]) => {
            const placed = layout.flows[index] ?? { fromTop: 0, toTop: 0, height: 0 };
            const thick = Math.max(placed.height, 1);
            return (
              <g
                key={index}
                className={styles.flow}
                data-back={isBack || undefined}
                data-on={isOn(index) || undefined}
                style={{ color: colorOf(from) }}
                {...mark({ flow: index, of: from, side: "out" })}
              >
                {!isPaper && <path className={styles.reach} d={paths[index]} />}
                <path className={styles.ribbon} d={paths[index]} />
                {/* The line of a flow that goes back is always thin. Its ends have its real size. */}
                {isBack && (
                  <path
                    className={styles.stub}
                    d={boxAt(leftOf(layout.nodes[from]?.layer ?? 0) + nodeWidth, placed.fromTop, 5, thick)}
                  />
                )}
                {isBack && (
                  <path
                    className={styles.stub}
                    d={boxAt(leftOf(layout.nodes[to]?.layer ?? 0) - 5, placed.toTop, 5, thick)}
                  />
                )}
              </g>
            );
          })}
        {layout.nodes.map(({ layer, top, height: own }, index) => (
          <path
            key={index}
            className={styles.node}
            data-on={isNodeOn(index) || undefined}
            d={boxAt(leftOf(layer), top, nodeWidth, Math.max(own, 1))}
            fill={colorOf(index)}
            {...mark({ node: index })}
          />
        ))}
      </svg>
      {layout.nodes.map(({ layer, top, height: own }, index) => (
        <span
          key={index}
          className={styles.label}
          data-end={layer === last || undefined}
          data-lines={own + gap >= 34 ? 2 : 1}
          style={{
            top: top + own / 2,
            maxWidth: labelRoom(layer),
            ...(layer === last ? { right: size.width - leftOf(layer) + 6 } : { left: leftOf(layer) + nodeWidth + 6 }),
          }}
        >
          <span className={styles.name}>{nodes[index]?.label}</span>
          <span className={styles.value}>{format.number(nodes[index]?.text ?? "")}</span>
        </span>
      ))}
      {tip !== undefined && (
        <span
          className={styles.tip}
          style={{
            top: tip.at.y,
            ...(tip.at.x > size.width / 2 ? { right: size.width - tip.at.x + 14 } : { left: tip.at.x + 14 }),
          }}
          data-low={tip.at.isLow || undefined}
        >
          <strong>{tip.title}</strong>
          <span>{tip.value}</span>
          <span className={styles.more}>{tip.more}</span>
        </span>
      )}
    </div>
  );
  if (isPaper) {
    return drawing;
  }
  const said = current === undefined ? undefined : wordsOf(chart, current);
  return (
    <div
      ref={area}
      className={styles.area}
      data-parts
      role="application"
      aria-roledescription="parts of a chart"
      aria-label={`${describe(chart)}. Up and down go through the names, left and right through their flows${handler === undefined ? "" : `, and Enter does this: ${handler.action}`}.`}
      tabIndex={0}
      onKeyDown={onKeyDown}
      onFocus={() => {
        setHasFocus(true);
      }}
      onBlur={() => {
        setHasFocus(false);
      }}
    >
      {drawing}
      <span className="visually-hidden" role="status">
        {said === undefined ? "" : `${said.title}: ${said.value}, ${said.more}`}
      </span>
    </div>
  );
}

/** Every flow in a line of its own, for a phone, a small card, or a chain with many layers. */
function FlowList({ chart }: { chart: SankeyChart }) {
  const { flows, nodes, format } = chart;
  const handler = use(PartContext);
  const list = useRef<HTMLOListElement>(null);
  const [reached, setReached] = useState(0);
  const most = Math.max(...flows.map(({ value }) => value));
  const stop = Math.min(reached, flows.length - 1);
  const onKeyDown = (event: KeyboardEvent<HTMLOListElement>) => {
    const next = { ArrowDown: stop + 1, ArrowUp: stop - 1, Home: 0, End: flows.length - 1 }[event.key];
    if (handler === undefined || next === undefined || event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    event.preventDefault();
    const inside = Math.min(Math.max(next, 0), flows.length - 1);
    setReached(inside);
    list.current?.querySelectorAll("button")[inside]?.focus();
  };
  return (
    <ol
      ref={list}
      className={styles.list}
      aria-label={`${describe(chart)}, the largest first`}
      tabIndex={handler === undefined ? 0 : undefined}
      onKeyDown={onKeyDown}
    >
      {flows.map((flow, index) => {
        const { from, to, text, value, isBack, part } = flow;
        const shares = sharesOf(chart, flow);
        return (
          // The button covers the line for a mouse.
          <li key={index} data-part={handler !== undefined || undefined}>
            <span className={styles.ends} title={part.label}>
              {nodes[from]?.label}
              <span aria-hidden="true"> → </span>
              <span className="visually-hidden"> to </span>
              {nodes[to]?.label}
            </span>
            <span className={styles.numbers}>
              {handler === undefined ? (
                <span className={styles.amount}>{format.number(text)}</span>
              ) : (
                <button
                  type="button"
                  className={styles.amount}
                  tabIndex={index === stop ? 0 : -1}
                  aria-label={`${part.label ?? ""}: ${format.number(text)}${shares === "" ? "" : `, ${shares}`}. ${handler.action}`}
                  onFocus={() => {
                    setReached(index);
                  }}
                  onClick={(event) => {
                    handler.choose(part, pointBelow(event.currentTarget));
                  }}
                >
                  {format.number(text)}
                </button>
              )}
              {shares !== "" && <span className={styles.shares}>{shares}</span>}
            </span>
            <span
              className={styles.bar}
              data-back={isBack || undefined}
              style={{
                width: `${String((value / most) * 100)}%`,
                color: `var(--chart-${String(nodes[from]?.color ?? "other")})`,
              }}
            />
          </li>
        );
      })}
    </ol>
  );
}
