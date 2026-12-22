import type { Value } from "../results/resultSet";
import { compareNumbers, difference } from "./decimal";
import { browserLanguage, type Format } from "./format";
import styles from "./Kpi.module.css";
import type { KpiCard } from "./model";

/** A single number, as large as its place allows. */
export function Kpi({ chart: { value, label, compare, format } }: { chart: KpiCard }) {
  const text = value === null ? "NULL" : format.number(value);
  // Digits are less than 0.68 as wide as high. A short number is limited by the height instead.
  const width = 100 / (Math.max(text.length, 6) * 0.68);
  return (
    <div className={styles.kpi}>
      <p
        className={value === null ? styles.null : styles.value}
        style={{ fontSize: `clamp(1.25rem, min(${width.toFixed(1)}cqi, 45cqb), 5rem)` }}
      >
        {text}
      </p>
      <p className={styles.label}>{label}</p>
      {compare !== undefined && <Comparison value={value} {...compare} format={format} />}
    </div>
  );
}

/** The change since the other number. It has no colour, because only people know whether more is better. */
function Comparison({ value, before, label, format }: { value: Value; before: Value; label: string; format: Format }) {
  const change = value === null || before === null ? undefined : difference(value, before);
  if (change === undefined || before === null) {
    return <p className={styles.comparison}>{label}: {before === null ? "NULL" : format.number(before)}</p>;
  }
  const direction = compareNumbers(change, "0");
  const share = Number(change) / Math.abs(Number(before));
  const percent = new Intl.NumberFormat(browserLanguage(), { style: "percent", maximumFractionDigits: 1, signDisplay: "exceptZero" });
  return (
    <p className={styles.comparison}>
      <span className={styles.change}>
        <span aria-hidden="true">{direction > 0 ? "▲" : direction < 0 ? "▼" : "="}</span>{" "}
        {direction > 0 ? "+" : ""}
        {format.number(change)}
        {Number.isFinite(share) && ` (${percent.format(share)})`}
      </span>{" "}
      from {format.number(before)}, {label}
    </p>
  );
}
