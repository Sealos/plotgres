/** The best of several attempts, because a busy machine only makes them slower. */
function measure(run: () => void): number {
  let best = Infinity;
  for (let attempt = 0; attempt < 5; attempt++) {
    const start = performance.now();
    run();
    best = Math.min(best, performance.now() - start);
  }
  return best;
}

/**
 * How many times longer ten times the input takes: about 10 if the time is linear, and
 * 100 if it is quadratic. `prepare` makes an input of a size, which is not measured. The
 * size doubles until the smaller input takes long enough to be measured, or `largest`.
 */
export function growth(prepare: (size: number) => () => void, first = 2000, largest = 256_000): number {
  let size = first;
  let run = prepare(size);
  let time = measure(run);
  while (time < 1 && size * 2 <= largest) {
    size *= 2;
    run = prepare(size);
    time = measure(run);
  }
  return measure(prepare(size * 10)) / Math.max(time, 0.05);
}

/** Far from both, so that noise does not decide. */
export const linear = 40;
