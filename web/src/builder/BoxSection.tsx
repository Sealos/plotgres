import { Button, Icon, IconButton, Select } from "../ui";
import styles from "./BuilderPanel.module.css";
import { noticesAt, optionsOf } from "./choices";
import { useBuilding } from "./context";
import { type Box, type Column, type Field, guessBox, newColumn, startBox, stopBox, type TimeBucket } from "./definition";
import { columnGroups, fieldKey, fieldOf } from "./fields";
import { fieldName } from "./words";

/** Offers the question about how values spread, if a table has an amount. */
export function StartBox() {
  const { definition, onChange, tables, choices, setOpen, sectionId } = useBuilding();
  const guess = guessBox(definition, tables, (field) => optionsOf(choices, tables, field));
  if (guess === undefined) {
    return null;
  }
  return (
    <section aria-labelledby={`${sectionId("box")}-title`} className={styles.section}>
      <header>
        <h2 id={`${sectionId("box")}-title`}>Distribution (box plot)</h2>
        <Button
          variant="quiet"
          icon="plus"
          onClick={() => {
            setOpen(undefined);
            onChange(startBox(definition, guess.box, guess.by));
            // Its button is gone, and the first choice comes in its place.
            window.setTimeout(() => { document.getElementById(sectionId("box"))?.querySelector("select")?.focus(); });
          }}
        >
          Add box plot
        </Button>
      </header>
    </section>
  );
}

const periods: readonly TimeBucket[] = ["year", "quarter", "month", "week", "day", "hour"];

/** Everything that somebody chooses for boxes, in place of columns, calculations and groups. */
export function BoxSection({ box }: { box: Box }) {
  const { definition, onChange, tables, choices, problems, warnings, sectionId, focusSection } = useBuilding();
  const id = sectionId("box");
  const [by] = definition.columns;
  const hasJoins = definition.joins.length > 0;
  const has = (field: Field) => optionsOf(choices, tables, field);
  const optionsFor = (chosen: Field | undefined, accepts: (field: Field) => boolean) => {
    const found = columnGroups(definition, tables, accepts).flatMap(({ label, options }) =>
      options.map((option) => ({ value: option.key, label: hasJoins && label !== "Formulas" ? `${label}.${option.label}` : option.label })));
    // One that is gone, or a value inside of JSON, stays visible, so that it can be replaced.
    return chosen === undefined || (chosen.json_path.length === 0 && found.some(({ value }) => value === fieldKey(chosen))) ? found : [{ value: "present", label: fieldName(chosen, definition) }, ...found];
  };
  const keyIn = (chosen: Field, options: readonly { value: string }[]) => (options[0]?.value === "present" ? "present" : fieldKey(chosen));
  const numbers = optionsFor(box, (field) => (field.formula !== "" || tables.category(field) === "number") && has(field)?.aggregates.some(({ aggregate }) => aggregate === "sum") === true);
  const groups = optionsFor(by, (field) => has(field)?.sortable === true);
  const buckets = by === undefined ? [] : (has(by)?.time_buckets ?? []);
  const split = (column: Column | undefined) => { onChange({ ...definition, columns: column === undefined ? [] : [column] }); };
  const said = [...new Set([...noticesAt(problems, "box"), ...noticesAt(problems, "columns[0]")].map(({ message }) => message))];
  return (
    <section aria-labelledby={`${id}-title`} className={styles.section}>
      <header>
        <h2 id={`${id}-title`}>Distribution (box plot)</h2>
        <IconButton
          icon="close"
          label="Remove box plot"
          onClick={() => {
            onChange(stopBox(definition, tables));
            focusSection("filters");
          }}
        />
      </header>
      <div id={id} className={styles.cohort}>
        <Select
          name="box-value"
          label="Values of"
          value={keyIn(box, numbers)}
          options={numbers}
          onChange={(event) => { if (event.target.value !== "present") { onChange({ ...definition, box: fieldOf(event.target.value) }); } }}
        />
        <Select
          name="box-group"
          label="A box for each"
          value={by === undefined ? "" : keyIn(by, groups)}
          options={[{ value: "", label: "None, one for all" }, ...groups]}
          onChange={(event) => {
            const key = event.target.value;
            if (key === "") {
              split(undefined);
            } else if (key !== "present") {
              const field = fieldOf(key);
              split(newColumn({ ...field, time_bucket: has(field)?.time_buckets?.includes("month") === true ? "month" : "" }));
            }
          }}
        />
        {by !== undefined && buckets.length > 0 && (
          <Select
            name="box-period"
            label="Each"
            value={by.time_bucket}
            options={[...periods.filter((period) => buckets.includes(period)).map((period) => ({ value: period, label: period })), { value: "", label: "exact value" }]}
            onChange={(event) => { split({ ...by, time_bucket: event.target.value as TimeBucket | "" }); }}
          />
        )}
        {said.map((message) => <p key={message} className={styles.problem}><Icon name="error" size={14} />{message}</p>)}
        {noticesAt(warnings, "box").map(({ message }) => <p key={message} className={styles.warning}><Icon name="warning" size={14} />{message}</p>)}
        <p className={styles.note}>
          A box has half of the values, with a line at the median. The whiskers end at the last value within one and a half lengths of the box. What is further away is an outlier.
        </p>
      </div>
    </section>
  );
}
