import { Button, Icon, IconButton, Select } from "../ui";
import styles from "./BuilderPanel.module.css";
import { noticesAt, optionsOf } from "./choices";
import { useBuilding } from "./context";
import {
  type Cohort,
  type CohortColumn,
  type CohortPeriod,
  type Field,
  guessCohort,
  startCohort,
  stopCohort,
} from "./definition";
import { fieldKey, fieldOf, tableColumns } from "./fields";

const lengths = [3, 6, 12, 18, 24, 36, 52, 60];

/** Offers the question about who comes back, if a table has a time. */
export function StartCohort() {
  const { definition, onChange, tables, choices, setOpen, sectionId } = useBuilding();
  const cohort = guessCohort(definition, tables, (field) => optionsOf(choices, tables, field));
  if (cohort === undefined) {
    return null;
  }
  return (
    <section aria-labelledby={`${sectionId("cohort")}-title`} className={styles.section}>
      <header>
        <h2 id={`${sectionId("cohort")}-title`}>Retention (cohorts)</h2>
        <Button
          variant="quiet"
          icon="plus"
          onClick={() => {
            setOpen(undefined);
            onChange(startCohort(definition, cohort));
            // Its button is gone, and the first choice comes in its place.
            window.setTimeout(() => {
              document.getElementById(sectionId("cohort"))?.querySelector("select")?.focus();
            });
          }}
        >
          Show cohorts
        </Button>
      </header>
    </section>
  );
}

/** Everything that somebody chooses for cohorts, in place of columns, calculations and groups. */
export function CohortSection({ cohort }: { cohort: Cohort }) {
  const { definition, onChange, tables, choices, problems, sectionId, focusSection } = useBuilding();
  const id = sectionId("cohort");
  const { period, periods } = cohort;
  const change = (changes: Partial<Cohort>) => {
    onChange({ ...definition, cohort: { ...cohort, ...changes } });
  };
  const hasJoins = definition.joins.length > 0;
  const optionsFor = (chosen: CohortColumn, accepts: (field: Field) => boolean) => {
    const found = tableColumns(definition, tables, accepts).flatMap(({ label, options }) =>
      options.map((option) => ({ value: option.key, label: hasJoins ? `${label}.${option.label}` : option.label })),
    );
    const value = fieldKey(chosen);
    // One that is gone stays visible, so that it can be replaced.
    return found.some((option) => option.value === value)
      ? found
      : [{ value, label: `${chosen.column} (missing)` }, ...found];
  };
  const chooseColumn = (key: string): CohortColumn => {
    const { alias, column } = fieldOf(key);
    return { alias, column };
  };
  const has = (field: Field) => optionsOf(choices, tables, field);
  const said = [...new Set(noticesAt(problems, "cohort").map(({ message }) => message))];
  return (
    <section aria-labelledby={`${id}-title`} className={styles.section}>
      <header>
        <h2 id={`${id}-title`}>Retention (cohorts)</h2>
        <IconButton
          icon="close"
          label="Remove cohorts"
          onClick={() => {
            onChange(stopCohort(definition, tables));
            focusSection("filters");
          }}
        />
      </header>
      <div id={id} className={styles.cohort}>
        <Select
          name="cohort-who"
          label="Who"
          hint="Tells people apart, such as the customer."
          value={fieldKey(cohort.who)}
          options={optionsFor(cohort.who, (field) => has(field)?.sortable === true)}
          onChange={(event) => {
            change({ who: chooseColumn(event.target.value) });
          }}
        />
        <Select
          name="cohort-time"
          label="When they came"
          value={fieldKey(cohort.time)}
          options={optionsFor(cohort.time, (field) => has(field)?.time_buckets?.includes("month") === true)}
          onChange={(event) => {
            change({ time: chooseColumn(event.target.value) });
          }}
        />
        <div className={styles.pair}>
          <Select
            name="cohort-period"
            label="Each"
            value={period}
            options={[
              { value: "month", label: "month" },
              { value: "week", label: "week" },
            ]}
            onChange={(event) => {
              change({ period: event.target.value as CohortPeriod });
            }}
          />
          <Select
            name="cohort-periods"
            label="How many"
            value={String(periods)}
            options={[...new Set([...lengths, periods])]
              .sort((a, b) => a - b)
              .map((count) => ({ value: String(count), label: String(count) }))}
            onChange={(event) => {
              change({ periods: Number(event.target.value) });
            }}
          />
        </div>
        {said.map((message) => (
          <p key={message} className={styles.problem}>
            <Icon name="error" size={14} />
            {message}
          </p>
        ))}
        <p className={styles.note}>
          Shows the newest {periods} {period}s in which people came for the first time, and the first {periods} {period}
          s of each.
        </p>
        <p className={styles.note}>
          A filter on {cohort.time.column} only chooses which of these {period}s are shown. Every other filter also
          counts for the first time: it is the first one that matches.
        </p>
      </div>
    </section>
  );
}
