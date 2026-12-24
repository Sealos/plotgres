import styles from "./Bars.module.css";
import { nullLabel } from "./format";
import { describeChart, type Drawing, type SeriesChart } from "./model";
import { Tooltip } from "../ui";
import { areInSequence, leavesOutNames, shortNames } from "./names";

/** The least height of a bar with its name, in pixels. The same as in the styles. */
const lowest = 22;
/** More names than this are not read one by one. */
const mostBars = 60;
const none: ReadonlySet<string> = new Set();

/**
 * Whether the bars of a chart lie, with their names before them and their values behind. They do if
 * they compare amounts of things that have names, and nothing was set that needs a vertical axis.
 * If there are too many for the height they lie and scroll, rather than stand without their names.
 */
export function areLying(chart: Drawing, width: number, height: number): chart is SeriesChart {
  if (chart.type !== "bar" || chart.goals.length > 0 || areInSequence(chart) || chart.series.length !== 1 || chart.series[0]?.overBars === true || chart.x.length > mostBars) {
    return false;
  }
  const { limits, titles, x } = chart;
  const isPlain = limits.min === undefined && limits.max === undefined && titles.x === "" && titles.y === "";
  const isPositive = chart.series[0]?.numbers.every((number) => number === null || number >= 0) === true;
  return isPlain && isPositive && width >= 150 && (x.length * lowest <= height || leavesOutNames(chart, width));
}

/** Bars of a single series, as a list: the values are exact, and everyone can read them. */
export function Bars({ chart, width }: { chart: SeriesChart; width: number }) {
  const [series] = chart.series;
  if (series === undefined) {
    return null;
  }
  const names = series.numbers.map((_, index) => chart.xText(index));
  // As in the styles.
  const shorter = shortNames(names, width * 0.4);
  const longest = series.numbers.reduce<number>((most, number) => Math.max(most, number ?? 0), 0);
  return (
    <ol className={styles.bars} aria-label={describeChart(chart, none)} tabIndex={0}>
      {series.numbers.map((number, index) => {
        const [name = "", shown = name] = [names[index], shorter[index]];
        const value = series.valueAt(index);
        return (
          <li key={index}>
            {shown === name ? <span className={styles.name}>{name}</span> : (
              // The whole name is read by pointing at it, by touching it and with the keyboard.
              <Tooltip text={name} repeatsLabel onPress>
                {(props) => <button {...props} type="button" aria-label={name} className={styles.name}>{shown}</button>}
              </Tooltip>
            )}
            <span className={styles.track}>
              {number !== null && number > 0 && (
                <span className={styles.bar} style={{ width: `${String((number / longest) * 100)}%`, background: `var(--chart-${String(series.color)})` }} />
              )}
            </span>
            <span className={styles.value}>{value === null || value === undefined ? nullLabel : chart.format.number(value)}</span>
          </li>
        );
      })}
    </ol>
  );
}
