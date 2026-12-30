import { useId, useState } from "react";

import { Button, Icon, IconButton, Select, TextField } from "../ui";
import styles from "./BuilderPanel.module.css";
import { noticesAt } from "./choices";
import { useBuilding } from "./context";
import { type Field, guessBox, type Histogram, startHistogram, stopHistogram } from "./definition";
import { fieldOf } from "./fields";
import { useFieldOptions } from "./fieldOptions";

/** Offers the question about how often numbers occur, if a table has an amount. */
export function StartHistogram() {
  const { definition, onChange, tables, setOpen, sectionId } = useBuilding();
  const { has } = useFieldOptions();
  const guess = guessBox(definition, tables, has);
  if (guess === undefined) {
    return null;
  }
  return (
    <section aria-labelledby={`${sectionId("histogram")}-title`} className={styles.section}>
      <header>
        <h2 id={`${sectionId("histogram")}-title`}>Distribution (histogram)</h2>
        <Button
          variant="quiet"
          icon="plus"
          onClick={() => {
            setOpen(undefined);
            onChange(startHistogram(definition, guess.box));
            // Its button is gone, and the first choice comes in its place.
            window.setTimeout(() => {
              document.getElementById(sectionId("histogram"))?.querySelector("select")?.focus();
            });
          }}
        >
          Add histogram
        </Button>
      </header>
    </section>
  );
}

type By = "auto" | "groups" | "width";
const usualGroups = 20;

/** Everything that somebody chooses for a histogram, in place of columns, calculations and groups. */
export function HistogramSection({ histogram }: { histogram: Histogram }) {
  const { definition, onChange, tables, problems, warnings, sectionId, focusSection } = useBuilding();
  const { numbers: numbersFor, keyIn } = useFieldOptions();
  const id = sectionId("histogram");
  const hint = useId();
  const { groups, width, ...field } = histogram;
  const by: By = width > 0 ? "width" : groups > 0 ? "groups" : "auto";
  const numbers = numbersFor(field);
  const change = (next: { field?: Field; groups?: number; width?: number }) => {
    onChange({
      ...definition,
      histogram: { ...(next.field ?? field), groups: next.groups ?? 0, width: next.width ?? 0 },
    });
  };
  const said = [...new Set(noticesAt(problems, "histogram").map(({ message }) => message))];
  return (
    <section aria-labelledby={`${id}-title`} className={styles.section}>
      <header>
        <h2 id={`${id}-title`}>Distribution (histogram)</h2>
        <IconButton
          icon="close"
          label="Remove histogram"
          onClick={() => {
            onChange(stopHistogram(definition, tables));
            focusSection("filters");
          }}
        />
      </header>
      <div id={id} className={styles.cohort}>
        <Select
          name="histogram-value"
          label="Values of"
          value={keyIn(field, numbers)}
          options={numbers}
          // A width that fits one column seldom fits another.
          onChange={(event) => {
            if (event.target.value !== "present") {
              change({ field: fieldOf(event.target.value), groups });
            }
          }}
        />
        <Select
          name="histogram-by"
          label="Groups"
          value={by}
          options={[
            { value: "auto", label: "Chosen for you" },
            { value: "groups", label: "About this many" },
            { value: "width", label: "Of this width" },
          ]}
          onChange={(event) => {
            const next = event.target.value as By;
            change(next === "groups" ? { groups: usualGroups } : next === "width" ? { width: 10 } : {});
          }}
        />
        {by === "groups" && (
          <NumberOf
            key="groups"
            name="histogram-groups"
            label="Number of groups"
            value={groups}
            hint={hint}
            accepts={(number) => Number.isInteger(number) && number >= 2 && number <= 200}
            onChange={(next) => {
              change({ groups: next });
            }}
            problem="A whole number from 2 to 200."
          />
        )}
        {by === "width" && (
          <NumberOf
            key="width"
            name="histogram-width"
            label="Width of each group"
            value={width}
            hint={hint}
            accepts={(number) => number > 0 && Number.isFinite(number)}
            onChange={(next) => {
              change({ width: next });
            }}
            problem="A number above zero, such as 10 or 0.5."
          />
        )}
        {said.map((message) => (
          <p key={message} className={styles.problem}>
            <Icon name="error" size={14} />
            {message}
          </p>
        ))}
        {noticesAt(warnings, "histogram").map(({ message }) => (
          <p key={message} className={styles.warning}>
            <Icon name="warning" size={14} />
            {message}
          </p>
        ))}
        <p id={hint} className={styles.note}>
          Counts every row that matches the filters, in groups of equal width.
          {by === "groups" && " Widths are rounded, so you may get a few more or fewer groups."} For dates, group by a
          period instead.
        </p>
      </div>
    </section>
  );
}

/** A number that is only taken when it is one that can be used. */
function NumberOf({
  name,
  label,
  value,
  hint,
  accepts,
  onChange,
  problem,
}: {
  name: string;
  label: string;
  value: number;
  hint: string;
  accepts: (number: number) => boolean;
  onChange: (number: number) => void;
  problem: string;
}) {
  /** What somebody typed, as long as it stands for the present value. Another one can come from an earlier version. */
  const [typed, setTyped] = useState({ text: String(value), value });
  const text = typed.value === value ? typed.text : String(value);
  const isRight = text.trim() !== "" && accepts(Number(text));
  return (
    <TextField
      name={name}
      label={label}
      inputMode="decimal"
      autoComplete="off"
      aria-describedby={hint}
      value={text}
      error={isRight ? undefined : problem}
      onChange={(event) => {
        const next = event.target.value;
        const isNext = next.trim() !== "" && accepts(Number(next));
        setTyped({ text: next, value: isNext ? Number(next) : value });
        if (isNext) {
          onChange(Number(next));
        }
      }}
    />
  );
}
