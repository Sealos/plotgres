import {
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type ReactNode,
  use,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import chartStyles from "./Chart.module.css";
import { type Measure, measureIn } from "./measure";
import { PaperContext, waitingMark } from "./paper";
import { PartContext, pointBelow, type ScreenPoint } from "./part";
import styles from "./TreeFrame.module.css";
import { describePart, describeTree, nextPath, partAtPath, sharesOf, type TreeChart } from "./treeModel";
import { type Size, sizeOf, watchSize } from "./watchSize";

const keys = ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"];

/** What the drawing has to fit into. */
export interface Room extends Size {
  measure: Measure;
}

/** The attribute that says which part an element is. */
export const pathMark = (path: readonly number[]) => ({ "data-path": path.join(".") });

const elementOf = (target: EventTarget) => (target instanceof Element ? target.closest("[data-path]") : null);
const pathOf = (element: Element | null) => element?.getAttribute("data-path")?.split(".").map(Number);

/**
 * What a treemap and a sunburst have in common: the arrow keys, the tooltip, and what a press does. `children` draws the parts
 * for a room, and marks each with pathMark. `current` is the part that the keyboard has reached, and `below` what only paper has.
 */
export function TreeFrame({
  chart,
  children,
  below,
}: {
  chart: TreeChart;
  children: (room: Room, current: string | undefined) => ReactNode;
  below?: (room: Room) => ReactNode;
}) {
  const paper = use(PaperContext);
  const handler = use(PartContext);
  const container = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size>();
  const [measure, setMeasure] = useState<Measure>();
  const paperHeight = paper?.height;
  useLayoutEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    setMeasure(() => measureIn(element));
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

  /** Where the keyboard is, in the chart that it was in. */
  const [reached, setReached] = useState<{ chart: TreeChart; path: readonly number[] }>();
  const [pointed, setPointed] = useState<{ chart: TreeChart; path: readonly number[]; at: ScreenPoint }>();
  const isPointed = pointed !== undefined;
  // The tooltip has a place in the window, and what it is about moves away from it.
  useEffect(() => {
    if (!isPointed) {
      return;
    }
    const close = () => {
      setPointed(undefined);
    };
    window.addEventListener("scroll", close, { capture: true, passive: true });
    return () => {
      window.removeEventListener("scroll", close, { capture: true });
    };
  }, [isPointed]);
  const current = reached?.chart === chart ? reached.path : undefined;
  const room = useMemo(
    () => (size === undefined || measure === undefined ? undefined : { ...size, measure }),
    [size, measure],
  );
  const currentKey = current?.join(".");
  // The tooltip follows the pointer, and there can be thousands of parts that stay as they are.
  const drawing = useMemo(() => (room === undefined ? null : children(room, currentKey)), [children, room, currentKey]);
  const picture = (
    <div
      role="img"
      aria-label={describeTree(chart)}
      className={styles.picture}
      style={paperHeight === undefined ? undefined : { height: "auto", minHeight: paperHeight }}
    >
      {drawing}
    </div>
  );
  if (paper !== undefined) {
    return (
      <div ref={container} className={styles.paper} {...(room === undefined ? waitingMark : {})}>
        {picture}
        {room === undefined ? null : below?.(room)}
      </div>
    );
  }

  const elementAt = (path: readonly number[]) => container.current?.querySelector(`[data-path="${path.join(".")}"]`);
  /** A block that is too small for its heading has no element of its own. Its first part is where it is. */
  const pointAt = (path: readonly number[]): ScreenPoint => {
    const element = elementAt(path) ?? elementAt([...path, 0]) ?? container.current;
    return element == null ? { x: 0, y: 0 } : pointBelow(element);
  };
  const choose = (path: readonly number[], at: ScreenPoint) => {
    const found = partAtPath(chart, path);
    if (found !== undefined && handler !== undefined) {
      setPointed(undefined);
      handler.choose(found.part, at);
    }
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    if (keys.includes(event.key)) {
      event.preventDefault();
      const path = nextPath(chart, current, event.key);
      setReached({ chart, path });
      setPointed({ chart, path, at: pointAt(path) });
    } else if (event.key === "Escape" && pointed !== undefined) {
      setPointed(undefined);
    } else if ((event.key === "Enter" || event.key === " ") && handler !== undefined && current !== undefined) {
      event.preventDefault();
      choose(current, pointAt(current));
    }
  };
  const onPointerMove = (event: PointerEvent) => {
    if (event.pointerType === "touch") {
      // It scrolls the page. A tap is a click.
      return;
    }
    const path = pathOf(elementOf(event.target));
    setPointed(path && { chart, path, at: { x: event.clientX, y: event.clientY } });
  };
  const onClick = (event: MouseEvent) => {
    const path = pathOf(elementOf(event.target));
    if (path === undefined) {
      return;
    }
    if (handler === undefined) {
      // A finger cannot point, so a tap says what the part is.
      setPointed({ chart, path, at: { x: event.clientX, y: event.clientY } });
    } else {
      choose(path, { x: event.clientX, y: event.clientY });
    }
  };
  return (
    <div
      ref={container}
      className={styles.frame}
      data-pressable={handler !== undefined || undefined}
      role="application"
      aria-roledescription="parts of a chart"
      aria-label={`Parts of the chart. The left and right arrow keys go through them${chart.levels.length > 1 ? ", and down and up go into a part and back" : ""}.${handler === undefined ? "" : ` Enter does this: ${handler.action}.`}`}
      tabIndex={0}
      onKeyDown={onKeyDown}
      onBlur={() => {
        setPointed(undefined);
        setReached(undefined);
      }}
      onPointerMove={onPointerMove}
      onPointerLeave={(event) => {
        if (event.pointerType !== "touch") {
          setPointed(undefined);
        }
      }}
      onClick={onClick}
    >
      {picture}
      <span className="visually-hidden" role="status">
        {current === undefined ? "" : describePart(chart, current)}
      </span>
      {pointed?.chart === chart && <Tooltip chart={chart} path={pointed.path} at={pointed.at} />}
    </div>
  );
}

/** Above everything else and never outside of the window, because a small card has no room for it. */
function Tooltip({ chart, path, at }: { chart: TreeChart; path: readonly number[]; at: ScreenPoint }) {
  const element = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const tip = element.current;
    if (tip === null) {
      return;
    }
    // Not in every browser, nor in tests. Then it is only where it is.
    if ("showPopover" in tip && !tip.matches(":popover-open")) {
      tip.showPopover();
    }
    const { width, height } = tip.getBoundingClientRect();
    const beside = (place: number, own: number, room: number) =>
      Math.max(place + 12 + own <= room ? place + 12 : place - 12 - own, 4);
    tip.style.left = `${String(beside(at.x, width, window.innerWidth))}px`;
    tip.style.top = `${String(beside(at.y, height, window.innerHeight))}px`;
  });
  const found = partAtPath(chart, path);
  if (found === undefined) {
    return null;
  }
  return (
    <div ref={element} popover="manual" aria-hidden="true" className={styles.tip}>
      <div className={chartStyles.tooltip}>
        <div className={chartStyles.tooltipTitle}>{found.part.label}</div>
        <div className={chartStyles.tooltipRow}>
          <span className={chartStyles.key} style={{ color: `var(--chart-${String(found.color)})` }} />
          <span className={chartStyles.tooltipLabel}>{chart.label}</span>
          <strong>{chart.format.number(found.text)}</strong>
        </div>
        {sharesOf(found, partAtPath(chart, path.slice(0, -1))).map((share) => (
          <div key={share} className={chartStyles.tooltipNote}>
            {share}
          </div>
        ))}
      </div>
    </div>
  );
}
