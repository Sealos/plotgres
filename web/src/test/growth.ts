/** Of Node, whose other types the web app must not see. */
declare const process: {
  threadCpuUsage: (since?: { user: number; system: number }) => { user: number; system: number };
};

/** The smaller input takes this many milliseconds, if it can be that large. */
const measurable = 0.5;
const fewest = 3;
const most = 12;

/** Milliseconds of the processor, which do not count while something else has it. */
function time(run: () => void): number {
  const start = process.threadCpuUsage();
  run();
  const { user, system } = process.threadCpuUsage(start);
  return (user + system) / 1000;
}

/** Far from both, so that noise does not decide. */
export const linear = 3.5;

/**
 * How many times longer one input takes than ten that are a tenth of its size: about 1 if
 * the time is linear, and 10 if it is quadratic. Both are the same amount of work, so a
 * slow machine changes them alike. `prepare` makes an input of a size, which is not
 * measured. The size doubles until the smaller one can be measured, or up to `largest`.
 *
 * Other work only makes an attempt slower, so the best ones count. There are more of them
 * while the answer looks wrong, which helps against noise, but not against a quadratic time.
 */
export function growth(prepare: (size: number) => () => void, first = 2000, largest = 256_000): number {
  let size = first;
  let small = prepare(size);
  // The first run also compiles the code.
  small();
  while (time(small) < measurable && size * 2 <= largest) {
    size *= 2;
    small = prepare(size);
  }
  const large = prepare(size * 10);
  const tenSmall = () => {
    for (let count = 0; count < 10; count++) {
      small();
    }
  };
  let [bestSmall, bestLarge] = [Infinity, Infinity];
  const ratio = () => bestLarge / Math.max(bestSmall, 0.05);
  for (let attempt = 0; attempt < fewest || (attempt < most && ratio() >= linear); attempt++) {
    bestSmall = Math.min(bestSmall, time(tenSmall));
    bestLarge = Math.min(bestLarge, time(large));
  }
  return ratio();
}
