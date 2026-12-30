import styles from "../editor/Parameters.module.css";
import { kindOf } from "../charts/kinds";
import { parseTime } from "../charts/format";
import { firstRowOf, textOfFirstRow } from "../results/firstRow";
import type { ResultColumn, ResultSet } from "../results/resultSet";
import { momentOf, timeColumn } from "../results/timeline";
import { quoteName } from "../sql/quoting";
import { Button, Icon } from "../ui";
import { changeType } from "./changeType";
import { hasColumnsOf, type NamedChartSpec, namedColumns, suggestSeries } from "./visualization";

interface FigureNoticeProps {
  result: ResultSet | undefined;
  /** The chart that was chosen, or that is on the screen. */
  chart: NamedChartSpec | undefined;
  onChange: (chart: NamedChartSpec) => void;
  /** Sorts the question by a column, with the newest first. Absent for SQL, whose author does that. */
  onNewestFirst?: ((column: ResultColumn) => void) | undefined;
  /** Whether that is possible for a column. */
  canSort?: (column: ResultColumn) => boolean;
  /** Whether the question is written in SQL. */
  isSql?: boolean;
}

/** Whether the row with the latest date is one up to now, so that it comes first if the newest does. With a limit, later ones can be missing. */
function endsUpToNow(result: ResultSet, column: number): boolean {
  if (result.truncated || result.limited === true) {
    return false;
  }
  let latest: { text: string; time: number } | undefined;
  for (let row = 0; row < result.rowCount; row++) {
    const text = result.value(row, column);
    const time = parseTime(text)?.instant;
    if (text !== null && time !== undefined && (latest === undefined || time > latest.time)) {
      latest = { text, time };
    }
  }
  return latest !== undefined && momentOf(result).hasBegun(latest.text) !== false;
}

/** The same numbers with a place for every row: a line over time, and bars over anything else. */
function withEveryRow(
  result: ResultSet,
  chart: NamedChartSpec,
  dates: ResultColumn | undefined,
): NamedChartSpec | undefined {
  const suggested = suggestSeries(result);
  // Of several columns with dates, it has to be the one of which the notice speaks.
  const isOther =
    suggested !== undefined &&
    dates !== undefined &&
    dates.name !== suggested.x &&
    namedColumns(result.columns).includes(dates);
  const start: NamedChartSpec | undefined = isOther
    ? { type: "line", x: dates.name, series: suggested.series }
    : suggested;
  // Of numbers alone, the axis can be the number itself, which says nothing.
  if (start === undefined || start.type === "kpi" || start.x === "" || start.x === chart.series[0]?.column) {
    return undefined;
  }
  const next = changeType(result, { ...chart, x: start.x }, start.type);
  return start.group === undefined ? next : { ...next, group: start.group, combine: start.combine ?? "sum" };
}

/**
 * Says above the result that a chart with one number leaves out rows, also while the table is open: somebody who adds a month to
 * a count sees it at that moment. It changes nothing by itself. The latest row is what most people want, so it needs no words.
 */
export function FigureNotice({
  result,
  chart,
  onChange,
  onNewestFirst,
  canSort = () => true,
  isSql = false,
}: FigureNoticeProps) {
  if (
    result === undefined ||
    chart === undefined ||
    result.partial === true ||
    result.rowCount === 0 ||
    kindOf(chart.type).rows !== 1 ||
    !hasColumnsOf(result, chart)
  ) {
    return null;
  }
  const first = firstRowOf(result);
  const text = textOfFirstRow(first);
  if (text === undefined || first.place === "latest") {
    return null;
  }
  const at = timeColumn(result.columns);
  const dates = at === undefined ? undefined : result.columns[at];
  const canBeLatest =
    first.place === "oldest" &&
    first.each === true &&
    at !== undefined &&
    dates !== undefined &&
    endsUpToNow(result, at);
  const every = withEveryRow(result, chart, dates);
  return (
    <div className={styles.missing} role="note">
      <Icon name="warning" size={14} />
      <div>
        <p>
          {`The ${chart.type === "kpi" ? "KPI card" : "gauge"} shows one number: ${text.replace(/^T/, "t")}. `}
          {canBeLatest && isSql && (
            <>
              To show the latest, sort it with <code>ORDER BY {quoteName(dates.name)} DESC</code>.{" "}
            </>
          )}
          {canBeLatest && onNewestFirst !== undefined && canSort(dates) && (
            <>
              <Button
                onClick={() => {
                  onNewestFirst(dates);
                }}
              >
                Show the latest
              </Button>{" "}
            </>
          )}
          {every !== undefined && (
            <Button
              onClick={() => {
                onChange(every);
              }}
            >
              {every.type === "line" ? "Show as a line" : "Show as bars"}
            </Button>
          )}
        </p>
      </div>
    </div>
  );
}
