import { vi } from "vitest";

/** The height of the window of jsdom. */
const height = 768;

/**
 * jsdom draws nothing, so everything is at the same place. This puts the cards of a page one below the other, each as high as the
 * window. Returns a function that scrolls to a card.
 */
export function placeCards(keys: readonly string[]): (key: string) => void {
  let first = 0;
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const index = keys.indexOf(this.getAttribute("data-card") ?? "");
    return index < 0 ? new DOMRect() : new DOMRect(0, (index - first) * height, 1024, height);
  });
  return (key) => {
    first = keys.indexOf(key);
  };
}
