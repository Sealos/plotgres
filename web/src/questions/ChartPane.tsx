import { useId, useMemo } from "react";

import { Chart } from "../charts/Chart";
import type { ChartType } from "../charts/model";
import { isNumeric, type ResultSet } from "../results/resultSet";
import { visualizationIcons } from "../app/library";
import { Checkbox, EmptyState, Icon, Select } from "../ui";
import styles from "./ChartPane.module.css";
import { canStack, type NamedChartSpec, namedColumns, suggestChart } from "./visualization";

const chartTypes: readonly { value: ChartType; label: string }[] = [
  { value: "line", label: "Line" },
  { value: "area", label: "Area" },
  { value: "bar", label: "Bar" },
  { value: "pie", label: "Pie" },
  { value: "scatter", label: "Scatter" },
];

interface ChartPaneProps {
  result: ResultSet;
  label: string;
  /** What was chosen. Until then, the result decides. */
  chart: NamedChartSpec | undefined;
  onChange: (chart: NamedChartSpec) => void;
}

/** A chart with its settings beside it. */
export function ChartPane({ result, label, chart, onChange }: ChartPaneProps) {
  const id = useId();
  const { columns } = result;
  const spec = useMemo(() => chart ?? suggestChart(columns), [chart, columns]);
  if (spec === undefined) {
    return (
      <EmptyState title="Nothing to draw">
        A chart needs a column with numbers and another one for its axis. Every column needs a name of its own.
      </EmptyState>
    );
  }

  const named = namedColumns(columns).map(({ name }) => name);
  const numeric = namedColumns(columns).filter(({ type }) => isNumeric(type)).map(({ name }) => name);
  const chosen = spec.series.map(({ column }) => column);
  // What the result lost stays visible, so that it can be replaced.
  const xOptions = named.includes(spec.x) ? named : [spec.x, ...named];
  const seriesOptions = [...chosen.filter((name) => !numeric.includes(name)), ...numeric];
  const change = (changes: Partial<NamedChartSpec>) => { onChange({ ...spec, ...changes }); };
  const slices = spec.type === "pie";

  return (
    <div className={styles.pane}>
      <form className={styles.settings} aria-label="Chart settings" onSubmit={(event) => { event.preventDefault(); }}>
        <fieldset className={styles.types}>
          <legend className={styles.heading}>Chart</legend>
          {chartTypes.map(({ value: type, label: name }) => (
            <label key={type} title={name}>
              <input
                type="radio"
                name={`${id}-type`}
                className="visually-hidden"
                checked={spec.type === type}
                onChange={() => { change({ type, stacked: spec.stacked === true && canStack(type) }); }}
              />
              <Icon name={visualizationIcons[type]} />
              <span>{name}</span>
            </label>
          ))}
        </fieldset>
        <Select
          name="chart-x"
          label={slices ? "Slices" : "Horizontal axis"}
          value={spec.x}
          options={xOptions.map((name) => ({ value: name, label: name === "" ? "Choose" : name }))}
          onChange={(event) => { change({ x: event.target.value }); }}
        />
        <fieldset className={styles.series} aria-labelledby={`${id}-values`}>
          <div id={`${id}-values`} className={styles.heading}>Values</div>
          {seriesOptions.map((name) => (
            <Checkbox
              key={name}
              name={`series-${name}`}
              label={name}
              checked={chosen.includes(name)}
              // A chart without values cannot be saved.
              disabled={chosen.length === 1 && chosen[0] === name}
              onChange={(event) => {
                // In the order of the result, so that colours do not depend on the clicks.
                const known = new Map(spec.series.map((series) => [series.column, series]));
                const next = seriesOptions.filter((other) => (other === name ? event.target.checked : known.has(other)));
                change({ series: next.map((column) => known.get(column) ?? { column }) });
              }}
            />
          ))}
        </fieldset>
        {canStack(spec.type) && (
          <Checkbox
            name="chart-stacked"
            label="Stacked"
            checked={spec.stacked === true}
            onChange={(event) => { change({ stacked: event.target.checked }); }}
          />
        )}
      </form>
      <div className={styles.chart}>
        <Chart result={result} spec={spec} label={label} />
      </div>
    </div>
  );
}
