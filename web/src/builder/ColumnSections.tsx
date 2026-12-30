import { useState } from "react";

import { Button, Checkbox, Icon, IconButton, Select, TextField } from "../ui";
import styles from "./BuilderPanel.module.css";
import { isSortable, noticesAt, optionsOf } from "./choices";
import { useBuilding } from "./context";
import {
  addColumn,
  addFormula,
  addGroup,
  addSummary,
  type Aggregate,
  changeColumn,
  type Column,
  emptyField,
  hasPeriods,
  isSummary,
  maxColumns,
  moveColumn,
  newColumn,
  removeColumns,
  setAllColumns,
  type TimeBucket,
  usesOf,
  type WindowFunction,
  withWindow,
} from "./definition";
import {
  columnGroups,
  fieldKey,
  fieldOf,
  formulaGroups,
  insideKey,
  insideOf,
  newFormulaKey,
  tableColumns,
} from "./fields";
import { FieldSettings } from "./FieldSettings";
import { isIdentifier } from "../results/resultSet";
import { Item, Section } from "./Item";
import { aggregateName, bucketNames, columnName, fillHelp, windowHelp, windowNames } from "./words";

const isListed = ({ aggregate }: Column) => aggregate === "";
const isCalculated = ({ aggregate }: Column) => aggregate !== "";

/** The columns of one kind with their positions among all. */
const those = (columns: readonly Column[], accepts: (column: Column) => boolean) =>
  columns.map((column, index) => ({ column, index })).filter(({ column }) => accepts(column));

/** Cannot be the key of a column, whose name is never empty. */
const allKey = (alias: string) => fieldKey({ alias, column: "" });

/** The columns of a list of rows. */
export function ColumnsSection() {
  const { definition, onChange, tables, open, setOpen, problems } = useBuilding();
  const { columns } = definition;
  // A value inside of a column is not the column.
  const selected = new Set(columns.filter(({ json_path: path }) => path.length === 0).map(fieldKey));
  const groups = tableColumns(definition, tables).map((group) => {
    const all = allKey(group.label);
    if (group.options.every(({ key }) => selected.has(key))) {
      selected.add(all);
    }
    const options = group.options.flatMap((option) => {
      const category = tables.category(fieldOf(option.key));
      const inside = {
        key: insideKey(option.key),
        label: `A value inside ${option.label}`,
        icon: "plus" as const,
        leadsOn: true,
      };
      return category === "json" || category === "jsonb" ? [option, inside] : [option];
    });
    return { ...group, options: [{ key: all, label: "All columns" }, ...options] };
  });
  // They are at columns that are not shown.
  const isNeeded = problems.some(({ part }) => part.startsWith("columns[")) || open?.startsWith("columns[") === true;
  // What opened the list can go away, and the list stays until the person closes it.
  const [isShown, setShown] = useState(isNeeded);
  const [wasNeeded, setWasNeeded] = useState(isNeeded);
  if (isNeeded !== wasNeeded) {
    setWasNeeded(isNeeded);
    setShown(isShown || isNeeded);
  }
  // Several values can be inside of one column, so those are not chosen by it alone.
  const plain = (column: Column, key: string) => column.json_path.length === 0 && fieldKey(column) === key;
  return (
    <Section
      section="columns"
      title="Columns"
      add="Choose columns"
      groups={[...groups, ...formulaGroups(definition, columns.length < maxColumns)]}
      empty="There is no column."
      selected={selected}
      onAdd={(key) => {
        setOpen(undefined);
        if (key === newFormulaKey) {
          const { definition: next, name } = addFormula(definition, tables);
          onChange(addColumn(next, newColumn({ formula: name })));
          setOpen(`formulas[${String(definition.formulas.length)}]`, true);
          return;
        }
        const inside = insideOf(key);
        if (inside !== undefined) {
          if (columns.length < maxColumns) {
            onChange(addColumn(definition, newColumn(inside)));
            setOpen(`columns[${String(columns.length)}]`, true);
          }
          return;
        }
        const alias = usesOf(definition).find((use) => allKey(use.alias) === key)?.alias;
        if (alias !== undefined) {
          onChange(setAllColumns(definition, alias, tables, !selected.has(key)));
        } else if (columns.some((column) => plain(column, key))) {
          onChange(removeColumns(definition, (column) => plain(column, key), tables));
        } else if (columns.length < maxColumns) {
          onChange(addColumn(definition, newColumn(fieldOf(key))));
        }
      }}
    >
      <details
        className={styles.columns}
        open={isShown}
        onToggle={(event) => {
          setShown(event.currentTarget.open);
        }}
      >
        <summary>{`${String(columns.length)} ${columns.length === 1 ? "column" : "columns"}${columns.length === maxColumns ? ", which is the most" : ""}`}</summary>
        <ColumnItems section="columns" accepts={isListed} />
      </details>
      <NoticesAboutAll />
    </Section>
  );
}

/** Problems of the list as a whole. */
function NoticesAboutAll() {
  const { problems } = useBuilding();
  return problems
    .filter(({ part }) => part === "columns" || part === "json_path")
    .map(({ message }) => (
      <p key={message} className={styles.problem}>
        <Icon name="error" size={14} />
        {message}
      </p>
    ));
}

/** The calculation that is most likely wanted. */
function firstAggregate(name: string, aggregates: readonly { aggregate: Aggregate }[]): Aggregate {
  const wanted: Aggregate = isIdentifier({ name }) ? "count_distinct" : "sum";
  const has = (aggregate: Aggregate) => aggregates.some((option) => option.aggregate === aggregate);
  return has(wanted) ? wanted : has("count_distinct") ? "count_distinct" : "count";
}

const rowsKey = "\0rows";

/** What is calculated from the rows. */
export function SummarySection() {
  const { definition, onChange, tables, choices, setOpen } = useBuilding();
  const add = (key: string) => {
    if (key === newFormulaKey) {
      const { definition: withFormula, name } = addFormula(definition, tables);
      onChange(addSummary(withFormula, newColumn({ ...emptyField, formula: name, aggregate: "sum" })));
      setOpen(`formulas[${String(definition.formulas.length)}]`, true);
      return;
    }
    const field = fieldOf(key);
    const column = newColumn(
      key === rowsKey
        ? { aggregate: "count" }
        : { ...field, aggregate: firstAggregate(field.column, optionsOf(choices, tables, field)?.aggregates ?? []) },
    );
    const next = addSummary(definition, column);
    onChange(next);
    setOpen(key === rowsKey ? undefined : `columns[${String(next.columns.length - 1)}]`, true);
  };
  return (
    <Section
      section="summaries"
      title="Summarize"
      add="Add a calculation"
      groups={[
        { label: "All", options: [{ key: rowsKey, label: "Number of rows", icon: "questions" }] },
        ...tableColumns(definition, tables),
        ...formulaGroups(definition, true),
      ]}
      empty="There is nothing to calculate."
      onAdd={add}
    >
      <ColumnItems section="summaries" accepts={isCalculated} />
    </Section>
  );
}

/** For what each calculation is made. */
export function GroupSection() {
  const { definition, onChange, tables, choices, setOpen } = useBuilding();
  return (
    <Section
      section="groups"
      title="For each"
      add="Add a group"
      groups={columnGroups(definition, tables, (field) => {
        const options = optionsOf(choices, tables, field);
        return options?.sortable === true || options?.json_path === true;
      })}
      empty="There is no column that can form groups."
      onAdd={(key) => {
        const field = fieldOf(key);
        const options = optionsOf(choices, tables, field);
        const buckets = options?.time_buckets ?? [];
        // PostgreSQL can take only one list apart.
        const isTakenApart =
          options?.each_element === true && !definition.columns.some(({ each_element: each }) => each);
        const next = addGroup(
          definition,
          newColumn({ ...field, time_bucket: buckets.includes("month") ? "month" : "", each_element: isTakenApart }),
        );
        onChange(next);
        const at = next.columns.findIndex(isCalculated) - 1;
        const needsMore = buckets.length > 0 || options?.json_path === true || options?.each_element === true;
        setOpen(needsMore ? `columns[${String(at)}]` : undefined, true);
      }}
    >
      {isSummary(definition) && <ColumnItems section="groups" accepts={isListed} />}
    </Section>
  );
}

function ColumnItems({
  section,
  accepts,
}: {
  section: "columns" | "summaries" | "groups";
  accepts: (column: Column) => boolean;
}) {
  const items = those(useBuilding().definition.columns, accepts);
  return items.length === 0 ? null : (
    <ul className={styles.items}>
      {items.map(({ column, index }) => (
        <ColumnItem key={index} section={section} column={column} index={index} />
      ))}
    </ul>
  );
}

function ColumnItem({
  section,
  column,
  index,
}: {
  section: "columns" | "summaries" | "groups";
  column: Column;
  index: number;
}) {
  const { definition, onChange, tables, choices, setOpen, warnings, names } = useBuilding();
  const category = tables.category(column);
  const options = optionsOf(choices, tables, column);
  const words = columnName(column, definition, category);
  const change = (changes: Partial<Column>) => {
    onChange(changeColumn(definition, index, changes));
  };
  const move = (step: -1 | 1) => {
    const other = definition.columns[index + step];
    if (other === undefined || isListed(other) !== isListed(column)) {
      return undefined;
    }
    return () => {
      onChange(moveColumn(definition, index, step));
      setOpen(`columns[${String(index + step)}]`, step < 0 ? "up" : "down");
    };
  };
  const calculation = options?.aggregates.find(({ aggregate }) => aggregate === column.aggregate);
  const hasOtherGroups = definition.columns.some(
    ({ aggregate, time_bucket }) => aggregate === "" && time_bucket === "",
  );
  // It would be 100 for every period.
  const comparisons = (calculation?.window_functions ?? []).filter(
    (each) =>
      each !== "percent_of_period" || each === column.window_function || (hasPeriods(definition) && hasOtherGroups),
  );
  const buckets = options?.time_buckets ?? [];
  /** The key of the table whose rows are counted, if a join repeats them. Rows of tables that inherit from it can have the same key. */
  const source = tables.table(definition.source.alias);
  const [key, ...otherKeys] = source?.has_children === true ? [] : (source?.primary_key ?? []);
  const canCountOnce =
    column.aggregate === "count" &&
    column.column === "" &&
    column.formula === "" &&
    column.window_function === "" &&
    otherKeys.length === 0 &&
    noticesAt(warnings, `columns[${String(index)}]`).length > 0;
  // A JSON document has no order. A value inside of it has.
  const needsPath = section === "groups" && options?.sortable !== true && options?.json_path === true;
  return (
    <Item
      section={section}
      part={`columns[${String(index)}]`}
      name={words}
      text={
        <span className={styles.words}>
          {words}
          {column.label !== "" && <span className={styles.muted}>{` as ${column.label}`}</span>}
        </span>
      }
      waitsFor={needsPath ? "Choose a value inside it." : undefined}
      remedy={
        canCountOnce &&
        key !== undefined && (
          <Button
            onClick={() => {
              change({ alias: definition.source.alias, column: key, aggregate: "count_distinct" });
            }}
          >
            {`Count each row of ${definition.source.alias} once`}
          </Button>
        )
      }
      onRemove={() => {
        onChange(removeColumns(definition, (_, at) => at === index, tables));
      }}
      onMove={{ up: move(-1), down: move(1) }}
    >
      <FieldSettings
        field={column}
        onChange={(changes) => {
          const next = { ...column, ...changes };
          const possible = optionsOf(choices, tables, next);
          const same = possible?.aggregates.find(({ aggregate }) => aggregate === column.aggregate);
          const keepsComparison =
            possible === undefined || same?.window_functions?.some((each) => each === column.window_function) === true;
          change({
            ...changes,
            each_element: column.each_element && possible?.each_element === true,
            time_bucket: possible?.time_buckets?.find((bucket) => bucket === column.time_bucket) ?? "",
            ...(column.aggregate !== "" && possible !== undefined && same === undefined ? { aggregate: "count" } : {}),
            ...(keepsComparison ? {} : { window_function: "" }),
          });
        }}
      />
      {section === "summaries" && (column.column !== "" || column.formula !== "") && options !== undefined && (
        <Select
          name="aggregate"
          label="Calculate"
          value={column.aggregate}
          options={options.aggregates.map(({ aggregate }) => ({
            value: aggregate,
            label: aggregateName(aggregate, category),
          }))}
          onChange={(event) => {
            const next = options.aggregates.find(({ aggregate }) => aggregate === event.target.value);
            if (next !== undefined) {
              const keeps = next.window_functions?.some((each) => each === column.window_function) === true;
              change({ aggregate: next.aggregate, window_function: keeps ? column.window_function : "" });
            }
          }}
          data-autofocus
        />
      )}
      {section === "summaries" && comparisons.length > 0 && (
        <Select
          name="window"
          label="Show it as"
          value={column.window_function}
          options={[
            { value: "", label: "The number itself" },
            ...comparisons.map((each) => ({ value: each, label: windowNames[each] })),
          ]}
          hint={windowHelp(column, definition)}
          onChange={(event) => {
            const chosen = event.target.value as WindowFunction | "";
            onChange(withWindow(definition, index, chosen));
          }}
        />
      )}
      {section === "groups" && buckets.length > 0 && (
        <Select
          name="bucket"
          label="Each"
          value={column.time_bucket}
          options={[
            ...buckets.map((bucket) => ({ value: bucket, label: bucketNames[bucket] })),
            { value: "", label: category === "date" ? "date as it is" : "moment as it is" },
          ]}
          onChange={(event) => {
            change({ time_bucket: event.target.value as TimeBucket | "" });
          }}
          data-autofocus
        />
      )}
      {section === "groups" && column.time_bucket !== "" && hasPeriods(definition) && (
        <Checkbox
          name="fill"
          label={`Show every ${bucketNames[column.time_bucket]}, even without rows`}
          hint={fillHelp(column.time_bucket)}
          checked={definition.fill_periods}
          onChange={(event) => {
            onChange({ ...definition, fill_periods: event.target.checked });
          }}
        />
      )}
      {section === "groups" && (options?.each_element === true || column.each_element) && (
        <Select
          name="element"
          label="A group for"
          value={column.each_element ? "each" : "whole"}
          options={[
            { value: "each", label: "each value in the list" },
            { value: "whole", label: "each whole list" },
          ]}
          hint={
            column.each_element
              ? "A row with several values is in several groups, and one with an empty list in none."
              : undefined
          }
          onChange={(event) => {
            change({ each_element: event.target.value === "each" });
          }}
          data-autofocus
        />
      )}
      <TextField
        name="label"
        label="Heading"
        optional
        autoComplete="off"
        placeholder={column.label === "" ? names[index] : undefined}
        value={column.label}
        onChange={(event) => {
          change({ label: event.target.value });
        }}
      />
    </Item>
  );
}

const directions = {
  number: ["Smallest first", "Largest first"],
  time: ["Oldest first", "Newest first"],
  text: ["A to Z", "Z to A"],
} as const;

/** The order of the result, and how much of it. */
export function OrderSection() {
  const { definition, onChange, tables, choices, problems, sectionId } = useBuilding();
  const { columns, sorts, row_limit: limit } = definition;
  // As the server decides it. Rows of another question most often keep its order, and groups do not.
  const isUnsorted =
    sorts.length === 0 &&
    !(definition.fill_periods && hasPeriods(definition)) &&
    (isSummary(definition) || definition.source.question_id === "");
  const sorted = new Set(sorts.map(({ column }) => column));
  const nameOf = (column: Column) =>
    column.label === "" ? columnName(column, definition, tables.category(column)) : column.label;
  const directionsOf = (column: Column) => {
    const category = column.each_element ? tables.element(column) : tables.category(column);
    const keepsType = column.aggregate === "" || column.aggregate === "minimum" || column.aggregate === "maximum";
    if (!keepsType || category === "number" || category === "interval") {
      return directions.number;
    }
    return category === "date" || category === "timestamp" || category === "time" ? directions.time : directions.text;
  };
  return (
    <Section
      section="sorts"
      title="Sort"
      add="Add sort rule"
      groups={[
        {
          label: "Columns of the result",
          options: columns.flatMap((column, index) =>
            sorted.has(index) || !isSortable(choices, tables, column)
              ? []
              : [{ key: String(index), label: nameOf(column) }],
          ),
        },
      ].filter(({ options }) => options.length > 0)}
      empty="There is no other column to sort by."
      onAdd={(key) => {
        const column = Number(key);
        onChange({ ...definition, sorts: [...sorts, { column, descending: columns[column]?.aggregate !== "" }] });
      }}
    >
      {sorts.length > 0 && (
        <ul className={styles.items}>
          {sorts.map((sort, index) => {
            const column = columns[sort.column];
            if (column === undefined) {
              return null;
            }
            const [up, down] = directionsOf(column);
            const name = nameOf(column);
            return (
              <Item
                key={sort.column}
                section="sorts"
                part={`sorts[${String(index)}]`}
                name={`the sort rule for ${name}`}
                text={
                  <>
                    <span className={styles.words}>{name}</span>
                    <select
                      aria-label={`Sort order of ${name}`}
                      className={styles.direction}
                      value={sort.descending ? "down" : "up"}
                      onChange={(event) => {
                        onChange({
                          ...definition,
                          sorts: sorts.with(index, { ...sort, descending: event.target.value === "down" }),
                        });
                      }}
                    >
                      <option value="up">{up}</option>
                      <option value="down">{down}</option>
                    </select>
                  </>
                }
                onRemove={() => {
                  onChange({ ...definition, sorts: sorts.toSpliced(index, 1) });
                }}
              />
            );
          })}
        </ul>
      )}
      <div id={sectionId("limit")} className={styles.limit}>
        <TextField
          name="limit"
          label="Row limit"
          inputMode="numeric"
          autoComplete="off"
          placeholder="That of the connection"
          {...(limit > 0 && isUnsorted
            ? { hint: "Without a sort rule, the database decides which rows you get." }
            : {})}
          value={limit === 0 ? "" : String(limit)}
          error={noticesAt(problems, "row_limit")[0]?.message}
          onChange={(event) => {
            const digits = event.target.value.replace(/\D/g, "").slice(0, 9);
            onChange({ ...definition, row_limit: Number(digits) });
          }}
        />
        {limit > 0 && (
          <IconButton
            icon="close"
            label="Remove the row limit"
            onClick={() => {
              onChange({ ...definition, row_limit: 0 });
            }}
          />
        )}
      </div>
    </Section>
  );
}
