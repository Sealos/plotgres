/**
 * Calls `onSize` when an element gets another size, at once for the first time and then at most once for each picture of the
 * screen: while somebody drags an edge, a browser can tell of a new size more often than it draws. Returns what ends it.
 */
export function watchSize(element: Element, onSize: () => void): () => void {
  let frame: number | undefined;
  let isFirst = true;
  const observer = new ResizeObserver(() => {
    if (isFirst) {
      isFirst = false;
      onSize();
      return;
    }
    frame ??= requestAnimationFrame(() => {
      frame = undefined;
      onSize();
    });
  });
  observer.observe(element);
  return () => {
    observer.disconnect();
    if (frame !== undefined) {
      cancelAnimationFrame(frame);
    }
  };
}

export interface Size {
  width: number;
  height: number;
}

/** The size of an element. It is the same object if nothing changed, so that nothing is drawn again. */
export const sizeOf = ({ clientWidth: width, clientHeight: height }: Element, before: Size | undefined): Size =>
  before?.width === width && before.height === height ? before : { width, height };
