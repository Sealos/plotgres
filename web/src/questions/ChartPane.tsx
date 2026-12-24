import { type ReactNode, useId, useMemo, useState } from "react";

import { Chart } from "../charts/Chart";
import { haveSameUnits } from "../charts/axes";
import { colorNames, type ColorSlot, colorSlots } from "../charts/colors";
import { combineOf, type Combine } from "../charts/decimal";
import { createFormat, type DateStyle, type FormatSpec, type NumberStyle } from "../charts/format";
import { chartTypes, kindOf } from "../charts/kinds";
import { canCombine, hasOneSeries } from "../charts/model";
import { headingOf, isNumeric, isTemporal, type ResultColumn, type ResultSet } from "../results/resultSet";
import { Button, Checkbox, EmptyState, Icon, Select, type SelectOption, TextField, useWide } from "../ui";
import styles from "./ChartPane.module.css";
import { canGroup, canStack, hasAxes, type NamedChartSpec, namedColumns, type NamedGoalSpec, suggestChart, withoutHidden } from "./visualization";

const combinations: readonly { value: Combine; label: string }[] = [
  { value: "none", label: "Do not combine" },
  { value: "sum", label: "Add up" },
  { value: "average", label: "Average" },
  { value: "min", label: "Smallest" },
  { value: "max", label: "Largest" },
];

/** The examples are written as the browser would. */
function formatChoices() {
  const number = (numbers: NumberStyle, text: string) => createFormat({ numbers }).number(text);
  const date = (dates: DateStyle) => createFormat({ dates }).date("2026-01-31", false);
  const numbers: readonly { value: NumberStyle; label: string }[] = [
    { value: "auto", label: "Automatic" },
    { value: "plain", label: `Digits only: ${number("plain", "1234567")}` },
    { value: "compact", label: `Short: ${number("compact", "1234567")}` },
    { value: "percent", label: `Percent: 0.5 is ${number("percent", "0.5")}` },
  ];
  const dates: readonly { value: DateStyle; label: string }[] = [
    { value: "auto", label: `Automatic: ${date("auto")}` },
    ...(["iso", "short", "long", "month", "year"] as const).map((value) => ({ value, label: date(value) })),
  ];
  return { numbers, dates };
}


interface ChartPaneProps {
  result: ResultSet;
  label: string;
  /** What was chosen. Until then, the result decides. */
  chart: NamedChartSpec | undefined;
  onChange: (chart: NamedChartSpec) => void;
}

/** A chart with its settings beside it. */
export function ChartPane({ result, label, chart, onChange }: ChartPaneProps) {
  const spec = useMemo(() => chart ?? suggestChart(result), [chart, result]);
  const wide = useWide();
  const [open, setOpen] = useState(false);
  if (spec === undefined) {
    return (
      <EmptyState title="Nothing to draw">
        A chart needs a column with numbers and another one for its axis. Every column needs a name of its own.
      </EmptyState>
    );
  }
  return (
    <div className={styles.pane} data-settings={open || undefined}>
      {/* A phone has room for one of them. */}
      {!wide && (
        <Button icon={open ? "chart" : "administration"} className={styles.turn ?? ""} onClick={() => { setOpen(!open); }}>
          {open ? "Show the chart" : "Chart settings"}
        </Button>
      )}
      <form className={styles.settings} aria-label="Chart settings" onSubmit={(event) => { event.preventDefault(); }}>
        <Data result={result} spec={spec} onChange={onChange} />
        <Details result={result} spec={spec} onChange={onChange} />
      </form>
      <div className={styles.chart}>
        <Chart result={result} spec={spec} label={label} onGroup={canGroup(spec.type) ? (group) => { onChange(withoutHidden({ ...spec, group, combine: "sum" })); } : undefined} />
      </div>
    </div>
  );
}

/** What people read in place of the name of a column. One that is gone has only its name. */
const headingsOf = (columns: readonly ResultColumn[]) => {
  const headings = new Map(columns.map((column) => [column.name, headingOf(column)]));
  return (name: string) => headings.get(name) ?? name;
};

interface SettingsProps {
  result: ResultSet;
  spec: NamedChartSpec;
  onChange: (chart: NamedChartSpec) => void;
}

/** An empty value of a list stands for none, because a column has a name. */
const none: SelectOption = { value: "", label: "None" };

/** Which columns are drawn, and how. */
function Data({ result, spec, onChange }: SettingsProps) {
  const { columns } = result;
  const id = useId();
  const { type } = spec;
  const heading = headingsOf(columns);
  const toOptions = (names: readonly string[]) => names.map((name) => ({ value: name, label: heading(name) }));
  const named = namedColumns(columns).map(({ name }) => name);
  const numeric = namedColumns(columns).filter((column) => isNumeric(column.type)).map(({ name }) => name);
  const chosen = spec.series.map(({ column }) => column);
  // What the result lost stays visible, so that it can be replaced.
  const having = (name: string | undefined, names: readonly string[]) => (name === undefined || name === "" || names.includes(name) ? names : [name, ...names]);
  const seriesOptions = [...chosen.filter((name) => !numeric.includes(name)), ...numeric];
  const change = (changes: Partial<NamedChartSpec>) => { onChange(withoutHidden({ ...spec, ...changes })); };
  /** Changes a column that can be absent. */
  const choose = (key: "group" | "compare", name: string) => {
    onChange(withoutHidden(withOptional(spec, key, name === "" ? undefined : name)));
  };
  const kind = kindOf(type);
  const known = new Map(spec.series.map((series) => [series.column, series]));
  const isSingle = hasOneSeries(spec);

  return (
    <>
      <fieldset className={styles.types}>
        <legend className={styles.heading}>Chart</legend>
        {chartTypes.map((next) => (
          <label key={next} title={kindOf(next).name}>
            <input
              type="radio"
              name={`${id}-type`}
              className="visually-hidden"
              aria-label={kindOf(next).name}
              checked={type === next}
              onChange={() => {
                // A card has no axis, so what comes after it needs one.
                const x = kindOf(next).places !== undefined && spec.x === "" ? (suggestChart(result)?.x ?? "") : spec.x;
                // What is on the right among bars has to be a line.
                const series = kindOf(next).lines ? spec.series.map((item) => (item.rightAxis === true ? { ...item, asLine: true } : item)) : spec.series;
                change({ type: next, x, series, stacked: spec.stacked === true && canStack(next) });
              }}
            />
            <Icon name={kindOf(next).icon} />
            <span>{kindOf(next).short}</span>
          </label>
        ))}
      </fieldset>
      {kind.places !== undefined && (
        <Select
          name="chart-x"
          label={kind.places}
          value={spec.x}
          options={[...(spec.x === "" ? [{ value: "", label: "Choose a column" }] : []), ...toOptions(having(spec.x, named))]}
          onChange={(event) => {
            const x = event.target.value;
            onChange(withOptional({ ...spec, x }, "group", spec.group === x ? undefined : spec.group));
          }}
        />
      )}
      {kind.groups !== undefined && (
        <Select
          name="chart-group"
          label={kind.groups}
          value={spec.group ?? ""}
          options={[none, ...toOptions(having(spec.group, named.filter((name) => name !== spec.x)))]}
          onChange={(event) => { choose("group", event.target.value); }}
        />
      )}
      {isSingle ? (
        <Select
          name="chart-value"
          label="Value"
          value={chosen[0] ?? ""}
          options={[...(chosen.length === 0 ? [{ value: "", label: "Choose a column" }] : []), ...toOptions(seriesOptions)]}
          onChange={(event) => {
            const column = event.target.value;
            change({ series: [known.get(column) ?? { column }] });
          }}
        />
      ) : (
        <fieldset className={styles.series} aria-labelledby={`${id}-values`}>
          <div id={`${id}-values`} className={styles.heading}>Values</div>
          {seriesOptions.map((name) => (
            <Checkbox
              key={name}
              name={`series-${name}`}
              label={heading(name)}
              checked={chosen.includes(name)}
              // A chart without values cannot be saved.
              disabled={chosen.length === 1 && chosen[0] === name}
              onChange={(event) => {
                // In the order of the result, not of the clicks.
                const next = seriesOptions.filter((other) => (other === name ? event.target.checked : known.has(other)));
                change({ series: next.map((column) => known.get(column) ?? { column }) });
              }}
            />
          ))}
        </fieldset>
      )}
      {kind.compares && (
        <Select
          name="chart-compare"
          label="Compare with"
          value={spec.compare ?? ""}
          options={[none, ...toOptions(having(spec.compare, numeric.filter((name) => name !== chosen[0])))]}
          onChange={(event) => { choose("compare", event.target.value); }}
        />
      )}
      {(kind.lines || kind.secondAxis) && !isSingle && spec.series.length > 1 && <Placing result={result} spec={spec} onChange={onChange} />}
      {canCombine(spec) && (
        <Select
          name="chart-combine"
          label="Rows for the same place"
          value={combineOf(spec)}
          options={combinations}
          onChange={(event) => { change({ combine: event.target.value as Combine }); }}
        />
      )}
      {canStack(type) && (
        <Checkbox
          name="chart-stacked"
          label="Stacked"
          checked={spec.stacked === true}
          onChange={(event) => { change({ stacked: event.target.checked }); }}
        />
      )}
    </>
  );
}

/** How each series is drawn, and on which axis. */
function Placing({ result, spec, onChange }: SettingsProps) {
  const { series, right = {}, format } = spec;
  const { lines } = kindOf(spec.type);
  const heading = headingsOf(result.columns);
  const choices = useMemo(() => formatChoices(), []);
  const onRight = series.filter(({ rightAxis }) => rightAxis === true);
  // Something that is drawn has to stay on the left.
  const drawnLeft = series.slice(0, kindOf(spec.type).series).filter(({ rightAxis }) => rightAxis !== true);
  const { format: rightFormat = {} } = right;
  const change = (changes: Partial<NonNullable<NamedChartSpec["right"]>>) => { onChange({ ...spec, right: { ...right, ...changes } }); };
  const changeFormat = (changes: Partial<FormatSpec>) => { change({ format: { ...rightFormat, ...changes } }); };
  return (
    <Fold title={lines ? "Lines and second axis" : "Second axis"} isOpen={series.some(({ asLine, rightAxis }) => asLine === true || rightAxis === true)}>
      {series.map((item) => (
        <Select
          key={item.column}
          name={`place-${item.column}`}
          label={lines ? `Draw ${heading(item.column)} as` : `Axis of ${heading(item.column)}`}
          value={item.rightAxis === true ? "right" : item.asLine === true ? "line" : "usual"}
          options={[
            { value: "usual", label: lines ? "Bars" : "Left" },
            ...(lines ? [{ value: "line", label: "Line" }] : []),
            ...(item.rightAxis === true || drawnLeft.some((other) => other !== item) ? [{ value: "right", label: lines ? "Line on the right axis" : "Right" }] : []),
          ]}
          onChange={(event) => {
            const place = event.target.value;
            const next = withOptional(withOptional(item, "asLine", lines && place !== "usual" ? true : undefined), "rightAxis", place === "right" ? true : undefined);
            onChange(withoutHidden({ ...spec, series: series.map((other) => (other === item ? next : other)) }));
          }}
        />
      ))}
      {onRight.length === 0 ? (
        <p className={styles.hint}>The right axis is for another unit, such as % beside €.{lines && " It is for lines, because the heights of bars side by side are compared."}</p>
      ) : (
        <>
          <TextField
            name="chart-right-title"
            label="Title of the right axis"
            autoComplete="off"
            maxLength={100}
            placeholder={onRight.map(({ column, label = "" }) => (label === "" ? heading(column) : label)).join(", ")}
            value={right.title ?? ""}
            onChange={(event) => { change({ title: event.target.value }); }}
          />
          <Select name="chart-right-numbers" label="Numbers on the right" value={rightFormat.numbers ?? "auto"} options={choices.numbers} onChange={(event) => { changeFormat({ numbers: event.target.value as NumberStyle }); }} />
          <NumberField
            name="chart-right-decimals"
            label="Decimals on the right"
            placeholder="Automatic"
            min={0}
            max={10}
            step={1}
            value={rightFormat.decimals}
            onChange={(decimals) => { change({ format: withOptional(rightFormat, "decimals", toDecimals(decimals)) }); }}
          />
          <div className={styles.pair}>
            <TextField name="chart-right-prefix" label="Before, right" autoComplete="off" maxLength={20} placeholder="€" value={rightFormat.prefix ?? ""} onChange={(event) => { changeFormat({ prefix: event.target.value }); }} />
            <TextField name="chart-right-suffix" label="After, right" autoComplete="off" maxLength={20} placeholder=" kg" value={rightFormat.suffix ?? ""} onChange={(event) => { changeFormat({ suffix: event.target.value }); }} />
          </div>
          {haveSameUnits(format, rightFormat) && <p className={styles.warning}>Both axes have the same unit. One axis compares such numbers better. If the units differ, write them before or after the numbers.</p>}
          <p className={styles.hint}>Where two axes meet or cross says nothing, because it depends on their scales. Both have zero at the same height, unless fixed ends of the left one leave no room for that.</p>
        </>
      )}
    </Fold>
  );
}

const mostGoals = 4;

/** Lines across the chart. */
function Goals({ result, spec, onChange }: SettingsProps) {
  const { goals = [], series } = spec;
  const heading = headingsOf(result.columns);
  const numeric = namedColumns(result.columns).filter((column) => isNumeric(column.type)).map(({ name }) => name);
  const hasRight = series.some(({ rightAxis }) => rightAxis === true);
  const set = (next: readonly NamedGoalSpec[]) => { onChange(withOptional(spec, "goals", next.length === 0 ? undefined : next)); };
  return (
    <Fold title="Goals and limits" isOpen={goals.length > 0}>
      {goals.map((goal, index) => {
        const change = (next: NamedGoalSpec) => { set(goals.map((other, place) => (place === index ? next : other))); };
        const { value, column, ...plain } = goal;
        const which = goals.length === 1 ? "goal" : `goal ${String(index + 1)}`;
        return (
          <div key={index} className={styles.item}>
            <TextField
              name={`goal-${String(index)}-label`}
              label={`Name of ${which}`}
              autoComplete="off"
              maxLength={100}
              placeholder={column === undefined ? "Goal" : heading(column)}
              value={goal.label ?? ""}
              onChange={(event) => { change(withOptional(goal, "label", event.target.value === "" ? undefined : event.target.value)); }}
            />
            <Select
              name={`goal-${String(index)}-column`}
              label={`Number of ${which}`}
              value={column ?? ""}
              options={[
                { value: "", label: "The same everywhere" },
                ...[...(column === undefined || numeric.includes(column) ? [] : [column]), ...numeric].map((name) => ({ value: name, label: `From ${heading(name)}` })),
              ]}
              onChange={(event) => { change(event.target.value === "" ? plain : { ...plain, column: event.target.value }); }}
            />
            {column === undefined && <NumberField name={`goal-${String(index)}-value`} label={`Value of ${which}`} placeholder="50000" value={value} onChange={(next) => { change(withOptional(goal, "value", next)); }} />}
            {hasRight && <Checkbox name={`goal-${String(index)}-right`} label="On the right axis" checked={goal.rightAxis === true} onChange={(event) => { change(withOptional(goal, "rightAxis", event.target.checked ? true : undefined)); }} />}
            <Button variant="quiet" onClick={() => { set(goals.filter((other) => other !== goal)); }}>{`Remove ${which}`}</Button>
          </div>
        );
      })}
      {goals.length < mostGoals && <Button onClick={() => { set([...goals, {}]); }}>{goals.length === 0 ? "Add a goal" : "Add another goal"}</Button>}
    </Fold>
  );
}

const toDecimals = (decimals: number | undefined) => (decimals === undefined ? undefined : Math.min(Math.max(Math.round(decimals), 0), 10));

/** What is changed rarely. */
function Details({ result, spec, onChange }: SettingsProps) {
  const { columns } = result;
  const { type, series, format = {} } = spec;
  const change = (changes: Partial<NamedChartSpec>) => { onChange({ ...spec, ...changes }); };
  const changeFormat = (changes: Partial<FormatSpec>) => { change({ format: { ...format, ...changes } }); };
  const choices = useMemo(() => formatChoices(), []);
  const heading = headingsOf(columns);
  const isDrawn = hasAxes(type) || type === "pie";
  // Groups are named by their values, and everything that shows one series has one name.
  const named = hasAxes(type) && spec.group !== undefined ? [] : type === "kpi" ? series.slice(0, 1) : type === "pie" ? [] : series;
  const positions = [spec.x, ...(canGroup(type) && spec.group !== undefined ? [spec.group] : [])];
  const hasDates = kindOf(type).places !== undefined && columns.some(({ name, type: columnType }) => positions.includes(name) && isTemporal(columnType));

  return (
    <>
      {isDrawn && (
        <Fold title={type === "pie" ? "Labels" : "Legend and labels"}>
          {/* Only the list beside a pie names its slices. */}
          {type !== "pie" && <Checkbox name="chart-legend" label="Legend" checked={spec.legend !== false} onChange={(event) => { change({ legend: event.target.checked }); }} />}
          <Checkbox
            name="chart-labels"
            label={type === "pie" ? "Values beside the shares" : "Values in the chart"}
            {...(type === "pie" ? {} : { hint: "Those that would overlap are left out." })}
            checked={spec.labels === true}
            onChange={(event) => { change({ labels: event.target.checked }); }}
          />
        </Fold>
      )}
      {kindOf(type).totals && (
        <Checkbox
          name="chart-totals"
          label="Totals"
          checked={spec.totals !== false && combineOf(spec) !== "none"}
          disabled={combineOf(spec) === "none"}
          onChange={(event) => { change({ totals: event.target.checked }); }}
        />
      )}
      {kindOf(type).shades && (
        <Checkbox name="chart-shading" label="Shade by value" checked={spec.shading === true} onChange={(event) => { change({ shading: event.target.checked }); }} />
      )}
      {hasAxes(type) && <Goals result={result} spec={spec} onChange={onChange} />}
      {named.length > 0 && (
        <Fold title={type === "kpi" || type === "pivot" ? "Names" : "Names and colours"}>
          {named.map((item) => {
            const changeItem = ({ label = item.label ?? "", color = item.color ?? 0 }: { label?: string; color?: number }) => {
              const next = { column: item.column, ...(item.asLine === true ? { asLine: true } : {}), ...(item.rightAxis === true ? { rightAxis: true } : {}), ...(label === "" ? {} : { label }), ...(color === 0 ? {} : { color: color as ColorSlot }) };
              change({ series: series.map((other) => (other === item ? next : other)) });
            };
            return (
              <div key={item.column} className={styles.item}>
                <TextField
                  name={`label-${item.column}`}
                  label={`Name of ${heading(item.column)}`}
                  autoComplete="off"
                  maxLength={200}
                  placeholder={heading(item.column)}
                  value={item.label ?? ""}
                  onChange={(event) => { changeItem({ label: event.target.value }); }}
                />
                {type !== "kpi" && type !== "pivot" && (
                  <Select
                    name={`color-${item.column}`}
                    label={`Colour of ${heading(item.column)}`}
                    value={String(item.color ?? 0)}
                    options={[{ value: "0", label: "Automatic" }, ...colorSlots.map((slot) => ({ value: String(slot), label: colorNames[slot] }))]}
                    onChange={(event) => { changeItem({ color: Number(event.target.value) }); }}
                  />
                )}
              </div>
            );
          })}
        </Fold>
      )}
      {hasAxes(type) && (
        <Fold title="Axes">
          <TextField name="chart-x-title" label="Horizontal title" autoComplete="off" maxLength={100} value={spec.xTitle ?? ""} onChange={(event) => { change({ xTitle: event.target.value }); }} />
          <TextField name="chart-y-title" label="Vertical title" autoComplete="off" maxLength={100} value={spec.yTitle ?? ""} onChange={(event) => { change({ yTitle: event.target.value }); }} />
          <div className={styles.pair}>
            <NumberField name="chart-y-min" label="Lowest" value={spec.yMin} onChange={(yMin) => { onChange(withOptional(spec, "yMin", yMin)); }} />
            <NumberField
              name="chart-y-max"
              label="Highest"
              value={spec.yMax}
              error={spec.yMin !== undefined && spec.yMax !== undefined && spec.yMin >= spec.yMax ? "Must be above the lowest." : undefined}
              onChange={(yMax) => { onChange(withOptional(spec, "yMax", yMax)); }}
            />
          </div>
          {kindOf(type).fromZero && <p className={styles.hint}>Zero is always on the axis, so that sizes can be compared.</p>}
        </Fold>
      )}
      <Fold title={hasDates ? "Numbers and dates" : "Numbers"}>
        <Select
          name="chart-numbers"
          label="Numbers"
          value={format.numbers ?? "auto"}
          options={choices.numbers}
          onChange={(event) => { changeFormat({ numbers: event.target.value as NumberStyle }); }}
        />
        <NumberField
          name="chart-decimals"
          label="Decimals"
          placeholder="Automatic"
          min={0}
          max={10}
          step={1}
          value={format.decimals}
          onChange={(decimals) => {
            change({ format: withOptional(format, "decimals", toDecimals(decimals)) });
          }}
        />
        <div className={styles.pair}>
          <TextField name="chart-prefix" label="Before" autoComplete="off" maxLength={20} placeholder="€" value={format.prefix ?? ""} onChange={(event) => { changeFormat({ prefix: event.target.value }); }} />
          <TextField name="chart-suffix" label="After" autoComplete="off" maxLength={20} placeholder=" kg" value={format.suffix ?? ""} onChange={(event) => { changeFormat({ suffix: event.target.value }); }} />
        </div>
        {hasDates && (
          <Select
            name="chart-dates"
            label="Dates"
            value={format.dates ?? "auto"}
            options={choices.dates}
            onChange={(event) => { changeFormat({ dates: event.target.value as DateStyle }); }}
          />
        )}
      </Fold>
    </>
  );
}

/** The object with a setting, or without it if there is none. */
function withOptional<T extends object, Key extends keyof T>(object: T, key: Key, value: T[Key] | undefined): T {
  return (value === undefined ? Object.fromEntries(Object.entries(object).filter(([other]) => other !== key)) : { ...object, [key]: value }) as T;
}

type NumberFieldProps = Omit<Parameters<typeof TextField>[0], "value" | "onChange" | "type"> & {
  value: number | undefined;
  /** Called with undefined when the field is empty. */
  onChange: (value: number | undefined) => void;
};

function NumberField({ value, onChange, ...props }: NumberFieldProps) {
  return (
    <TextField
      step="any"
      placeholder="Auto"
      {...props}
      type="number"
      value={value ?? ""}
      onChange={(event) => {
        const number = event.target.valueAsNumber;
        onChange(Number.isFinite(number) ? number : undefined);
      }}
    />
  );
}

function Fold({ title, isOpen = false, children }: { title: string; /** Only at first. */ isOpen?: boolean; children: ReactNode }) {
  const [open] = useState(isOpen);
  return (
    <details className={styles.fold} open={open}>
      <summary>{title}</summary>
      <div className={styles.folded}>{children}</div>
    </details>
  );
}
