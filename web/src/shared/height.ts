import { type RefObject, useEffect } from "react";

/** What the page around an embedded one gets each time the height changes. docs/sharing.md describes it. */
export interface HeightMessage {
  type: "plotgres:height";
  /** Pixels. */
  height: number;
}

/** The sites that are told. The browser delivers a message only if the page around this one is of that site. */
export function receivers(allowed: readonly string[], around: readonly string[] | undefined): readonly string[] {
  // Where the browser says which site it is, the others need no message that would only fail.
  const parent = around?.[0];
  return parent === undefined ? allowed : allowed.filter((origin) => origin === parent);
}

/** Tells the page around this one how high the content is, so that its frame needs no scroll bar. */
export function useReportedHeight(content: RefObject<HTMLElement | null>, allowed: readonly string[] | undefined) {
  useEffect(() => {
    const element = content.current;
    if (element === null || allowed === undefined || window.parent === window) {
      return;
    }
    // Not every browser has it.
    const { ancestorOrigins } = window.location as { ancestorOrigins?: DOMStringList };
    const targets = receivers(allowed, ancestorOrigins === undefined ? undefined : [...ancestorOrigins]);
    let last = 0;
    const observer = new ResizeObserver(() => {
      const height = Math.ceil(element.getBoundingClientRect().height);
      if (height === last) {
        return;
      }
      last = height;
      for (const origin of targets) {
        window.parent.postMessage({ type: "plotgres:height", height } satisfies HeightMessage, origin);
      }
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, [content, allowed]);
}
