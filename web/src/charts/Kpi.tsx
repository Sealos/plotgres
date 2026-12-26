import { use, useRef } from "react";

import type { Value } from "../results/resultSet";
import { compareNumbers, difference, shareOf } from "./decimal";
import { browserLanguage, type Format, nullLabel } from "./format";
import styles from "./Kpi.module.css";
import type { KpiCard } from "./model";
import { usePaperWidth } from "./paper";
import { PartContext, pointBelow } from "./part";
import { RowOfFigure } from "./RowOfFigure";

/** A single number, as large as its place allows. */
export function Kpi({ chart: { value, label, row, compare, format, part } }: { chart: KpiCard }) {
  const handler = use(PartContext);
  const text = value === null ? nullLabel : format.number(value);
  // Digits are less than 0.68 as wide as high. A short number is limited by the height instead.
  const width = 100 / (Math.max(text.length, 6) * 0.68);
  const element = useRef<HTMLDivElement>(null);
  // A small card has room for the number and for which row it is from. The rest is below them.
  const onPaper = usePaperWidth(element);
  return (
    <div ref={element} className={styles.kpi}>
      <p
        className={value === null ? styles.null : styles.value}
        style={{ fontSize: onPaper === undefined ? `clamp(1.25rem, min(${width.toFixed(1)}cqi, ${row === undefined ? "45cqb" : "45cqb, 100cqb - 3.25rem"}), 5rem)` : `${Math.max(Math.min((onPaper * width * 0.7) / 100, onPaper > 600 ? 80 : 36), 12).toFixed(1)}px` }}
      >
        {handler === undefined ? text : (
          <button type="button" className={styles.part} aria-label={`${text}. ${handler.action}`} onClick={(event) => { handler.choose(part, pointBelow(event.currentTarget)); }}>{text}</button>
        )}
      </p>
      <RowOfFigure row={row} />
      <p className={styles.label}>{label}</p>
      {compare !== undefined && <Comparison value={value} {...compare} format={format} />}
    </div>
  );
}

/** The change since the other number. It has no colour, because only people know whether more is better. */
function Comparison({ value, before, label, format }: { value: Value; before: Value; label: string; format: Format }) {
  const change = value === null || before === null ? undefined : difference(value, before);
  if (change === undefined || before === null) {
    return <p className={styles.comparison}>{label}: {before === null ? nullLabel : format.number(before)}</p>;
  }
  const direction = compareNumbers(change, "0");
  // Exact, because the numbers can be larger than those of JavaScript.
  const share = shareOf(change, before);
  const isKnown = share !== undefined && Number.isFinite(Number(share));
  // Half of the last digit that is written.
  const isTiny = isKnown && direction !== 0 && Math.abs(Number(share)) < 0.0005;
  const percent = new Intl.NumberFormat(browserLanguage(), { style: "percent", maximumFractionDigits: 1, signDisplay: "exceptZero" });
  return (
    <p className={styles.comparison}>
      <span className={styles.change}>
        <span aria-hidden="true">{direction > 0 ? "▲" : direction < 0 ? "▼" : "="}</span>{" "}
        {direction > 0 ? "+" : ""}
        {direction === 0 ? format.number(change) : format.notZero(change)}
        {isKnown && ` (${isTiny ? `less than ${percent.format(0.001).replace("+", "")}` : percent.format(share as Intl.StringNumericLiteral)})`}
      </span>{" "}
      from {format.number(before)}, {label}
    </p>
  );
}
