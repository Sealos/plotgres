/*
 * Where a popover opens in browsers without CSS anchor positioning. The others do this by themselves, see
 * `position-area` in the styles, and nothing here runs for them.
 */

/** Whether the browser puts a popover beside its button by itself. */
export const placesPopovers = () => typeof CSS !== "undefined" && CSS.supports("position-area: bottom");

export type Side = "below" | "centered" | "right";

/** The least distance to the edges of the window, in pixels. */
const edge = 8;

/** The nearest start at which something fits into the window. */
export const fit = (start: number, size: number, room: number) => Math.max(edge, Math.min(start, room - size - edge));

type Box = Pick<DOMRect, "left" | "right" | "top" | "bottom">;
interface Size {
  width: number;
  height: number;
}

/** The corner of a popover: at its side of the button, or at the other one if only that has room. */
export function cornerBeside(button: Box, popover: Size, room: Size, side: Side, gap = 4): { x: number; y: number } {
  if (side === "right" && button.right + gap + popover.width <= room.width - edge) {
    return {
      x: button.right + gap,
      y: fit((button.top + button.bottom - popover.height) / 2, popover.height, room.height),
    };
  }
  const below = button.bottom + gap;
  const above = button.top - gap - popover.height;
  const y = below + popover.height > room.height - edge && above >= edge ? above : below;
  const isTooWide = button.left + popover.width > room.width - edge;
  const x =
    side === "below"
      ? isTooWide
        ? button.right - popover.width
        : button.left
      : (button.left + button.right - popover.width) / 2;
  return { x: fit(x, popover.width, room.width), y: fit(y, popover.height, room.height) };
}

/** Tells the styles where a popover is. */
export function setCorner(popover: HTMLElement, { x, y }: { x: number; y: number }) {
  popover.style.setProperty("--popover-x", `${String(x)}px`);
  popover.style.setProperty("--popover-y", `${String(y)}px`);
}

/** Keeps an open popover beside its button, also while the page scrolls. Returns what ends that. */
export function placeBeside(button: Element, popover: HTMLElement, side: Side): () => void {
  if (placesPopovers()) {
    return () => undefined;
  }
  const place = () => {
    setCorner(
      popover,
      cornerBeside(
        button.getBoundingClientRect(),
        { width: popover.offsetWidth, height: popover.offsetHeight },
        { width: window.innerWidth, height: window.innerHeight },
        side,
      ),
    );
  };
  place();
  const observer = new ResizeObserver(place);
  observer.observe(popover);
  window.addEventListener("resize", place);
  // Whatever scrolls. Such an event does not bubble.
  document.addEventListener("scroll", place, { capture: true, passive: true });
  return () => {
    observer.disconnect();
    window.removeEventListener("resize", place);
    document.removeEventListener("scroll", place, { capture: true });
  };
}
