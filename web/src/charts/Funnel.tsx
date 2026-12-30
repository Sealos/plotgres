import { use } from "react";

import { nullLabel } from "./format";
import type { FunnelChart, FunnelStep } from "./funnelModel";
import styles from "./Funnel.module.css";
import { PartContext, pointBelow } from "./part";

/** What the shares of a step are of, in words, because a number alone does not say it. */
const sharesOf = ({ ofFirst, ofBefore }: FunnelStep, index: number): string =>
  [
    ...(ofFirst === undefined ? [] : [`${ofFirst} of the first step`]),
    // After one step, both are the same.
    ...(ofBefore === undefined || index === 1 ? [] : [`${ofBefore} of the step before`]),
  ].join(", ");

/** The steps as a list: the numbers are exact, and everyone can read them. */
export function Funnel({ chart: { steps, label, color, format } }: { chart: FunnelChart }) {
  const handler = use(PartContext);
  return (
    <ol
      className={styles.funnel}
      aria-label={`Funnel of ${label}, with ${steps.length === 1 ? "1 step" : `${String(steps.length)} steps`}`}
      tabIndex={0}
    >
      {steps.map((step, index) => {
        const { label: name, value, size, part } = step;
        const text = value === null ? nullLabel : format.number(value);
        const shares = sharesOf(step, index);
        return (
          // The button covers the step for a mouse. The keyboard has the button itself.
          <li key={index} data-part={handler !== undefined || undefined}>
            <span className={styles.name}>{name}</span>
            <span className={styles.space}>
              {size > 0 && (
                <span
                  className={styles.bar}
                  style={{ width: `${String(size * 100)}%`, background: `var(--chart-${String(color)})` }}
                />
              )}
            </span>
            <span className={styles.numbers}>
              {handler === undefined ? (
                <span className={styles.value}>{text}</span>
              ) : (
                <button
                  type="button"
                  className={styles.value}
                  aria-label={`${name}: ${text}${shares === "" ? "" : `, ${shares}`}. ${handler.action}`}
                  onClick={(event) => {
                    handler.choose(part, pointBelow(event.currentTarget));
                  }}
                >
                  {text}
                </button>
              )}
              {shares !== "" && <span className={styles.shares}>{shares}</span>}
            </span>
          </li>
        );
      })}
    </ol>
  );
}
