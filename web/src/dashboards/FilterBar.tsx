import { useId, useState } from "react";

import { ParameterInputs } from "../editor/Parameters";
import type { LoadList } from "../sql/choices";
import { type ParameterDeclaration, type ParameterInput, problemWith, resolveParameters } from "../sql/parameters";
import { describeValue } from "../sql/values";
import { Button, Icon, useWide } from "../ui";
import styles from "./FilterBar.module.css";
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
  /** Which cards each one changes, by the name of the filter. */
  reach?: Readonly<Record<string, string>>;
  /** Asks for the lists of the filters that have one. */
  loadList?: LoadList;
  onApply: (values: ParameterInput) => void;
}

/** More of them would leave a phone no room for the cards. */
const mostOnPhone = 2;

/** Without the fields that are empty. */
const entered = (values: ParameterInput): ParameterInput => Object.fromEntries(Object.entries(values).filter(([, value]) => value !== ""));

const of = (input: ParameterInput, name: string) => (Object.hasOwn(input, name) ? (input[name] ?? "") : "");

/**
 * The filters above the cards. What is chosen counts at once. What is typed counts with Enter or
 * when the field is left, because half a word is no value.
 */
export function FilterBar({ filters, values, expensive, hints = {}, reach = {}, loadList, onApply }: FilterBarProps) {
  const id = useId();
  const wide = useWide();
  const [open, setOpen] = useState(false);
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
  const below = Object.fromEntries(filters.flatMap((filter) => {
    const { name, type, defaultValue } = filter;
    // A date has it in its label.
    const isOther = defaultValue !== null && type !== "date" && type !== "timestamp" && of(values, name) !== "" && of(values, name) !== defaultValue;
    const parts = [of(hints, name), isOther ? `Default: ${describeValue(filter, defaultValue)}` : "", of(reach, name)].filter((part) => part !== "");
    return parts.length === 0 ? [] : [[name, parts.join(" · ")]];
  }));

  const collapses = !wide && filters.length > mostOnPhone;
  const summary = summaryOf(filters, values);
  return (
    <div className={styles.bar}>
      {collapses && (
        <button type="button" className={styles.toggle} aria-expanded={open} aria-controls={id} onClick={() => { setOpen(!open); }}>
          <Icon name="filter" />
          <span className={styles.summary}><strong>Filters</strong> {summary === "" ? "None chosen" : summary}</span>
          <Icon name="chevron-down" />
        </button>
      )}
      <div id={id} hidden={collapses && !open}>
        <ParameterInputs
          label="Filters"
          parameters={filters}
          values={fields}
          hints={below}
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
              {expensive ? <Button type="submit" variant={changed ? "primary" : "secondary"}>Apply</Button> : <button type="submit" hidden />}
              {/* It stays, so that the keyboard does not lose its place. */}
              <Button
                variant="quiet"
                aria-disabled={!changed && Object.keys(values).length === 0}
                // Leaving a field would apply it first.
                onMouseDown={(event) => { event.preventDefault(); }}
                onClick={reset}
              >
                Reset
              </Button>
            </>
          }
        />
      </div>
    </div>
  );
}
