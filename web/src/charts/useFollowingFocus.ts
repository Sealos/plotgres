import { useCallback, useEffect, useRef } from "react";

/** What can be pressed in a card: a chart, a bar, a cell of a pivot table or of a table, and a large number. */
const parts = "[role=application], li[data-part] button:last-child, td button, [role=gridcell][tabindex='0'], button[aria-label]";

/**
 * Keeps the place of somebody who uses the keyboard when a click filters the card that it was on, and what was pressed goes with
 * the old answer. Put the reference on something beside the card, and call the function when a part was pressed.
 */
export function useFollowingFocus(answer: unknown, isLoading: boolean) {
  const beside = useRef<HTMLSpanElement>(null);
  const pressed = useRef<Element>(null);
  useEffect(() => {
    if (isLoading || pressed.current === null) {
      return;
    }
    const isGone = !pressed.current.isConnected;
    pressed.current = null;
    // Whoever went on to something else stays there.
    if (isGone && document.activeElement === document.body) {
      beside.current?.parentElement?.querySelector<HTMLElement>(parts)?.focus();
    }
  }, [answer, isLoading]);
  const follow = useCallback(() => {
    pressed.current = document.activeElement === document.body ? null : document.activeElement;
  }, []);
  return { beside, follow };
}

/** What a screen reader says after a click that filters. Everybody else sees the filter change. */
export const saidOfFilter = (did: "set" | "removed", label: string) =>
  (did === "set" ? `Filtered by ${label}. The same again takes the filter out.` : "The filter is out again.");
