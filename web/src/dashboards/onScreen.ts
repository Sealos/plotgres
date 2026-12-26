/** How far the cards of this page are from what the window shows, in pixels, by their key. 0 is on the screen, also if it is only a part. */
export type Distances = ReadonlyMap<string, number>;

/**
 * Looks at the page, and does not remember anything: a card is somewhere else after each scroll, and also when one above it
 * gets another height. The queues ask only when a place is free. Every page with cards has their keys as `data-card`.
 */
export function distancesFromScreen(): Distances {
  return new Map([...document.querySelectorAll("[data-card]")].map((place) => {
    const { top, bottom } = place.getBoundingClientRect();
    const isOnScreen = bottom > 0 && top < window.innerHeight;
    // One that only touches the edge is not on it.
    return [place.getAttribute("data-card") ?? "", isOnScreen ? 0 : Math.max(top - window.innerHeight, -bottom, 1)];
  }));
}

/** One that the page does not have yet was added just now, by somebody who wants to see it. */
export const distanceOf = (distances: Distances, key: string): number => distances.get(key) ?? 0;

/** Takes the first of those that are nearest to the screen out of a queue. */
export function takeNearest<Item extends { key: string }>(queue: Item[], distances: Distances): Item | undefined {
  let best = 0;
  for (const [index, { key }] of queue.entries()) {
    if (distanceOf(distances, key) < distanceOf(distances, queue[best]?.key ?? "")) {
      best = index;
    }
  }
  return queue.splice(best, 1)[0];
}
