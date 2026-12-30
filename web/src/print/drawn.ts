/** Waits until everything inside is drawn, but not for ever: a picture below a map can be missing. */
export async function whenDrawn(element: HTMLElement, patience = 15_000): Promise<void> {
  const end = performance.now() + patience;
  do {
    // Not a frame of the animation, which a window in the background does not get.
    await new Promise((resolve) => {
      setTimeout(resolve, 30);
    });
  } while (element.querySelector("[data-waiting]") !== null && performance.now() < end);
}
