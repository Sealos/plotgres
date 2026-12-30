/** How far the cards of this page are from what the window shows, in pixels, by their key. 0 is on the screen, also if it is only a part. */
export type Distances = ReadonlyMap<string, number>;

/**
 * Looks at the page, and does not remember anything: a card is somewhere else after each scroll, and also when one above it
 * gets another height. It makes the browser work out the layout, so the queues ask only when a place is free and several cards
 * could get it. Every page with cards has their keys as `data-card`.
 */
export function distancesFromScreen(): Distances {
  return new Map(
    [...document.querySelectorAll("[data-card]")].map((place) => {
      const { top, bottom } = place.getBoundingClientRect();
      const isOnScreen = bottom > 0 && top < window.innerHeight;
      // One that only touches the edge is not on it.
      return [place.getAttribute("data-card") ?? "", isOnScreen ? 0 : Math.max(top - window.innerHeight, -bottom, 1)];
    }),
  );
}

/**
 * One that is not on the page comes last: in the editor, it is on a tab that is not open any more. One that was just added is not
 * there yet either. It gets a place that is free at once, and has its own place on the page before the next one is.
 */
export const distanceOf = (distances: Distances, key: string): number => distances.get(key) ?? Infinity;

/** Takes the first of those that are nearest to the screen out of a queue. */
export function takeNearest<Item extends { key: string }>(queue: Item[], look: () => Distances): Item | undefined {
  if (queue.length < 2) {
    return queue.shift();
  }
  const distances = look();
  let best = 0;
  for (const [index, { key }] of queue.entries()) {
    if (distanceOf(distances, key) < distanceOf(distances, queue[best]?.key ?? "")) {
      best = index;
    }
  }
  return queue.splice(best, 1)[0];
}
