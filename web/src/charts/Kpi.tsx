import { use, useRef } from "react";

import type { Value } from "../results/resultSet";
import { compareNumbers, difference, shareOf } from "./decimal";
import { FigureNote } from "./FigureNote";
import { browserLanguage, type Format, nullLabel } from "./format";
import styles from "./Kpi.module.css";
import type { KpiCard } from "./model";
import { sizeWithNote, useRoom } from "./noteRoom";
import { usePaperWidth } from "./paper";
import { PartContext, pointBelow } from "./part";

/** A single number, as large as its place allows. */
export function Kpi({ chart: { value, label, row, compare, format, part } }: { chart: KpiCard }) {
  const handler = use(PartContext);
  const text = value === null ? nullLabel : format.number(value);
  // Digits are less than 0.68 as wide as high. A short number is limited by the height instead.
  const digit = 0.68;
  const width = 100 / (Math.max(text.length, 6) * digit);
  const element = useRef<HTMLDivElement>(null);
  // A small card has room for the number and for which row it is from. The rest is below them.
  const room = useRoom(element, { content: `${label} ${compare?.before ?? ""} ${text}` });
  const notes = row === undefined ? [] : [row.text, ...row.short];
  const { form, size } = sizeWithNote(notes, text, room, digit);
  const onPaper = usePaperWidth(element);
  return (
    <div ref={element} className={styles.kpi}>
      <p
        className={value === null ? styles.null : styles.value}
        style={{ fontSize: onPaper === undefined ? (row === undefined ? `clamp(1.25rem, min(${width.toFixed(1)}cqi, 45cqb), 5rem)` : size) : `${Math.max(Math.min((onPaper * width * 0.7) / 100, onPaper > 600 ? 80 : 36), 12).toFixed(1)}px` }}
      >
        {handler === undefined ? text : (
          <button type="button" className={styles.part} aria-label={`${text}. ${handler.action}`} onClick={(event) => { handler.choose(part, pointBelow(event.currentTarget)); }}>{text}</button>
        )}
      </p>
      {row !== undefined && <FigureNote texts={notes} form={form} isWarning={row.isOldest} />}
      <p data-rest className={styles.label}>{label}</p>
      {compare !== undefined && <Comparison value={value} {...compare} format={format} />}
    </div>
  );
}

/** The change since the other number. It has no colour, because only people know whether more is better. */
function Comparison({ value, before, label, format }: { value: Value; before: Value; label: string; format: Format }) {
  const change = value === null || before === null ? undefined : difference(value, before);
  if (change === undefined || before === null) {
    return <p data-rest className={styles.comparison}>{label}: {before === null ? nullLabel : format.number(before)}</p>;
  }
  const direction = compareNumbers(change, "0");
  // Exact, because the numbers can be larger than those of JavaScript.
  const share = shareOf(change, before);
  const isKnown = share !== undefined && Number.isFinite(Number(share));
  // Half of the last digit that is written.
  const isTiny = isKnown && direction !== 0 && Math.abs(Number(share)) < 0.0005;
  const percent = new Intl.NumberFormat(browserLanguage(), { style: "percent", maximumFractionDigits: 1, signDisplay: "exceptZero" });
  return (
    <p data-rest className={styles.comparison}>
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
