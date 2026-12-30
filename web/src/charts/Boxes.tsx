import { use } from "react";

import styles from "./Boxes.module.css";
import type { BoxPlot, OneBox } from "./boxModel";
import { PartContext, pointBelow } from "./part";

const percent = (share: number) => `${(share * 100).toFixed(3)}%`;

/** What the drawing of a box says, without its median. */
const wordsOf = ({ low, q1, q3, high, outlierCount, valueCount }: OneBox) =>
  [
    `Half from ${q1.text} to ${q3.text}`,
    `whiskers from ${low.text} to ${high.text}`,
    outlierCount === 0
      ? "no outliers"
      : outlierCount === 1
        ? "1 outlier"
        : `${outlierCount.toLocaleString("en")} outliers`,
    valueCount === 1 ? "1 value" : `${valueCount.toLocaleString("en")} values`,
  ].join(", ");

/** Boxes that lie below each other, as a list. Their numbers are written too, so nobody has to read them from the scale. */
export function Boxes({ chart: { label, xLabel, boxes, ticks } }: { chart: BoxPlot }) {
  const handler = use(PartContext);
  return (
    <div
      className={styles.frame}
      tabIndex={0}
      role="group"
      aria-label={`Box plot, ${label}${xLabel === "" ? "" : ` by ${xLabel}`}`}
    >
      <ul className={styles.boxes}>
        {boxes.map((box, index) => {
          const { label: name, low, q1, median, q3, high, outliers, part } = box;
          const words = wordsOf(box);
          return (
            // The button covers the box for a mouse. The keyboard has the button itself.
            <li key={index} data-part={handler !== undefined || undefined}>
              <span className={styles.name}>{name === "" ? "All" : name}</span>
              <span className={styles.track}>
                <span className={styles.line} style={{ left: percent(low.at), width: percent(q1.at - low.at) }} />
                <span className={styles.line} style={{ left: percent(q3.at), width: percent(high.at - q3.at) }} />
                <span className={styles.end} style={{ left: percent(low.at) }} />
                <span className={styles.end} style={{ left: percent(high.at) }} />
                <span className={styles.box} style={{ left: percent(q1.at), width: percent(q3.at - q1.at) }} />
                <span className={styles.median} style={{ left: percent(median.at) }} />
                {outliers.map((at, place) => (
                  <span key={place} className={styles.outlier} style={{ left: percent(at) }} />
                ))}
              </span>
              <span className={styles.value}>
                <span className={styles.what}>Median </span>
                {handler === undefined ? (
                  median.text
                ) : (
                  <button
                    type="button"
                    aria-label={`${name === "" ? "All" : name}: median ${median.text}. ${words}. ${handler.action}`}
                    onClick={(event) => {
                      handler.choose(part, pointBelow(event.currentTarget));
                    }}
                  >
                    {median.text}
                  </button>
                )}
              </span>
              <span className={styles.words}>{words}</span>
            </li>
          );
        })}
      </ul>
      <div className={styles.scale} aria-hidden="true">
        <span className={styles.ticks}>
          {ticks.map(({ at, text }) => (
            <span
              key={at}
              style={{ left: percent(at) }}
              data-side={at < 0.08 ? "start" : at > 0.92 ? "end" : undefined}
            >
              {text}
            </span>
          ))}
        </span>
      </div>
    </div>
  );
}
