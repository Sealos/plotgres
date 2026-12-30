import { useId, useState } from "react";

import { ParameterInputs } from "../editor/Parameters";
import type { LoadList } from "../sql/choices";
import {
  labelOf,
  type ParameterDeclaration,
  type ParameterInput,
  problemWith,
  resolveParameters,
} from "../sql/parameters";
import { describeValue } from "../sql/values";
import { Button, Icon, useWide } from "../ui";
import styles from "./FilterBar.module.css";
import { FilterReach } from "./FilterReach";
import { noFilter, type Reach } from "./reach";
import { sameValues, summaryOf } from "./values";

interface FilterBarProps {
  filters: readonly ParameterDeclaration[];
  /** Those in the address, which the cards have. */
  values: ParameterInput;
  /**
   * Whether the cards take long. Then changes wait for a button, so that several of them start
   * the queries once. Otherwise each one counts at once.
   */
  expensive: boolean;
  /** Such as the days that a period means, by the name of the filter. */
  hints?: Readonly<Record<string, string>>;
  /** Which cards each one changes, by the name of the filter. Without one, it changes all of them. */
  reach?: Readonly<Record<string, Reach>>;
  /** Asks for the lists of the filters that have one. */
  loadList?: LoadList;
  onApply: (values: ParameterInput) => void;
}

/** Without the fields that are empty. */
const entered = (values: ParameterInput): ParameterInput =>
  Object.fromEntries(Object.entries(values).filter(([, value]) => value !== ""));

const of = (input: ParameterInput, name: string) => (Object.hasOwn(input, name) ? (input[name] ?? "") : "");

/**
 * The filters above the cards. What is chosen counts at once. What is typed counts with Enter or
 * when the field is left, because half a word is no value.
 */
export function FilterBar({ filters, values, expensive, hints = {}, reach = {}, loadList, onApply }: FilterBarProps) {
  const id = useId();
  const wide = useWide();
  /** Only a phone closes them, because it has little room above the cards. At first not if the cards wait for a value. */
  const [open, setOpen] = useState(() =>
    filters.some(
      (filter) =>
        problemWith(filter, of(values, filter.name)) !== undefined ||
        (filter.required && filter.defaultValue === null && of(values, filter.name) === ""),
    ),
  );
  /** Whether the keyboard is on Reset, which then stays, so that the keyboard does not lose its place. */
  const [onReset, setOnReset] = useState(false);
  const [fields, setFields] = useState(values);
  const [applied, setApplied] = useState(values);
  /** What this bar asked for last, which is then in the address. */
  const [sent, setSent] = useState<ParameterInput>();
  const [round, setRound] = useState(0);
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  if (!sameValues(applied, values)) {
    setApplied(values);
    setSent(undefined);
    if (sent === undefined || !sameValues(sent, values)) {
      // The address changed, for example with the Back button. What it has is shown as it is.
      setFields(values);
      setProblems(undefined);
      setRound(round + 1);
    }
  }
  const inAddress = Object.fromEntries(
    filters.flatMap((filter) => {
      const { name } = filter;
      const problem = of(fields, name) === of(values, name) ? problemWith(filter, of(values, name)) : undefined;
      return problem === undefined ? [] : [[name, problem]];
    }),
  );
  const changed = !sameValues(entered(fields), entered(values));
  const canReset = changed || Object.keys(values).length > 0;

  const apply = (next: ParameterInput) => {
    const resolved = resolveParameters(filters, next);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok && !sameValues(entered(next), entered(values))) {
      setSent(entered(next));
      onApply(entered(next));
    }
  };
  const reset = () => {
    setFields({});
    setProblems(undefined);
    setRound(round + 1);
    if (Object.keys(values).length > 0) {
      onApply({});
    }
  };

  /** Below each field: what its value means, the default once another value took its place, and which cards it changes. */
  const below = Object.fromEntries(
    filters.flatMap((filter) => {
      const { name, type, defaultValue } = filter;
      // A date has it in its label.
      const isOther =
        defaultValue !== null &&
        type !== "date" &&
        type !== "timestamp" &&
        of(values, name) !== "" &&
        of(values, name) !== defaultValue;
      const parts = [of(hints, name), isOther ? `Default: ${describeValue(filter, defaultValue)}` : ""]
        .filter((part) => part !== "")
        .join(" · ");
      const reached = Object.hasOwn(reach, name) ? reach[name] : undefined;
      const note =
        reached === undefined ? (
          parts
        ) : (
          <>
            {parts}
            {parts !== "" && " · "}
            <FilterReach label={labelOf(filter)} reach={reached} />
          </>
        );
      return note === "" ? [] : [[name, note]];
    }),
  );

  const summary = summaryOf(filters, values);
  return (
    <div className={styles.bar}>
      {!wide && (
        <button
          type="button"
          className={styles.toggle}
          aria-expanded={open}
          aria-controls={id}
          onClick={() => {
            setOpen(!open);
          }}
        >
          <Icon name="filter" />
          <span className={styles.summary}>
            <strong>Filters</strong> {summary === "" ? "None set" : summary}
          </span>
          <Icon name="chevron-down" />
        </button>
      )}
      <div id={id} hidden={!wide && !open}>
        <ParameterInputs
          label="Filters"
          parameters={filters}
          values={fields}
          hints={below}
          empty={noFilter}
          loadList={loadList}
          round={round}
          onChange={(next) => {
            setFields(next);
            setProblems(undefined);
          }}
          onCount={expensive ? undefined : apply}
          problems={problems ?? inAddress}
          onSubmit={apply}
          actions={
            <>
              {expensive ? (
                <Button type="submit" variant={changed ? "primary" : "secondary"}>
                  Apply
                </Button>
              ) : (
                <button type="submit" hidden />
              )}
              {(canReset || onReset) && (
                <Button
                  variant="quiet"
                  aria-disabled={!canReset}
                  onFocus={() => {
                    setOnReset(true);
                  }}
                  // Not if only the window lost the focus: this is still the active element then.
                  onBlur={({ currentTarget }) => {
                    setOnReset(document.activeElement === currentTarget);
                  }}
                  // Leaving a field would apply it first.
                  onMouseDown={(event) => {
                    event.preventDefault();
                  }}
                  onClick={reset}
                >
                  Reset
                </Button>
              )}
            </>
          }
        />
      </div>
    </div>
  );
}
