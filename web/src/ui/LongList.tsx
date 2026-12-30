import { useVirtualizer, useWindowVirtualizer, type Virtualizer } from "@tanstack/react-virtual";
import { type ReactNode, type RefObject, useEffect, useEffectEvent, useState } from "react";

interface LongListProps {
  count: number;
  /** The usual height of a line in pixels. The real one is measured. */
  size: number;
  /** Where the lines are. They scroll with the window, or with `scroller`. */
  list: RefObject<HTMLElement | null>;
  scroller?: RefObject<HTMLElement | null>;
  /** A line that is brought into view, and what it is about: another one is brought there too. */
  reveal?: { line: number; key: string | undefined };
  /** Called when the end comes close. */
  onEnd?: (() => void) | undefined;
  /** Draws the lines from `first` to `last`. Each needs `measure` as its ref, and its index as data-index. The others need the room `before` and `after`. */
  children: (lines: {
    first: number;
    last: number;
    before: number;
    after: number;
    measure: (line: Element | null) => void;
  }) => ReactNode;
}

/** So many lines are ready before and after what can be seen, for the arrow keys too. */
const overscan = 12;

/** A list that is hidden has no height. Without this, all of its lines would seem to be in view. */
const heightOr = (size: number) => (line: Element) => (line as HTMLElement).offsetHeight || size;

/** Draws only the lines of a long list that can be seen. It is loaded when there is such a list. */
export const LongList = ({ scroller, ...props }: LongListProps) =>
  scroller === undefined ? <InWindow {...props} /> : <InScroller {...props} scroller={scroller} />;

function InWindow(props: Omit<LongListProps, "scroller" | "reveal">) {
  const { count, size, list } = props;
  const [margin, setMargin] = useState(0);
  // What is above the list can get another height, and the page has it too then. The browser calls it at once as well.
  useEffect(() => {
    const observer = new ResizeObserver(() => {
      setMargin((list.current?.getBoundingClientRect().top ?? 0) + window.scrollY);
    });
    observer.observe(document.body);
    return () => {
      observer.disconnect();
    };
  }, [list]);
  // oxlint-disable-next-line react/incompatible-library -- As below.
  const lines = useWindowVirtualizer({
    count,
    estimateSize: () => size,
    measureElement: heightOr(size),
    overscan,
    scrollMargin: margin,
  });
  return <Lines {...props} lines={lines} margin={margin} />;
}

function InScroller({
  scroller,
  reveal,
  ...props
}: Omit<LongListProps, "scroller"> & { scroller: RefObject<HTMLElement | null> }) {
  const { count, size } = props;
  // The React Compiler, which this rule prepares for, is not in use.
  // oxlint-disable-next-line react/incompatible-library
  const lines = useVirtualizer({
    count,
    estimateSize: () => size,
    measureElement: heightOr(size),
    overscan,
    getScrollElement: () => scroller.current,
  });
  const line = reveal?.line ?? -1;
  const bring = useEffectEvent(() => {
    lines.scrollToIndex(line);
  });
  const isThere = line >= 0;
  const key = reveal?.key;
  useEffect(() => {
    if (isThere) {
      bring();
    }
  }, [isThere, key]);
  return <Lines {...props} lines={lines} margin={0} />;
}

function Lines<Scroller extends Element | Window>({
  count,
  onEnd,
  children,
  lines,
  margin,
}: Pick<LongListProps, "count" | "onEnd" | "children"> & { lines: Virtualizer<Scroller, Element>; margin: number }) {
  const shown = lines.getVirtualItems();
  const [first, last] = [shown[0], shown.at(-1)];
  const isNear = last !== undefined && last.index >= count - 1 - overscan;
  useEffect(() => {
    if (isNear) {
      onEnd?.();
    }
  }, [isNear, count, onEnd]);
  return children({
    first: first?.index ?? 0,
    last: last?.index ?? -1,
    before: (first?.start ?? margin) - margin,
    after: lines.getTotalSize() - ((last?.end ?? margin) - margin),
    measure: lines.measureElement,
  });
}
