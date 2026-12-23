import { useState } from "react";

import { ParameterInputs } from "../editor/Parameters";
import { type ParameterDeclaration, type ParameterInput, problemWithValue, resolveParameters } from "../sql/parameters";
import { Button } from "../ui";
import styles from "./FilterBar.module.css";
import { sameValues } from "./useCardRuns";

interface FilterBarProps {
  filters: readonly ParameterDeclaration[];
  /** Those in the address, which the cards have. */
  values: ParameterInput;
  onApply: (values: ParameterInput) => void;
}

/** Without the fields that are empty. */
const entered = (values: ParameterInput): ParameterInput => Object.fromEntries(Object.entries(values).filter(([, value]) => value !== ""));

/** The filters above the cards. What is typed counts once it is applied. */
export function FilterBar({ filters, values, onApply }: FilterBarProps) {
  const [fields, setFields] = useState(values);
  const [applied, setApplied] = useState(values);
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  if (!sameValues(applied, values)) {
    // The address changed, for example with the Back button.
    setApplied(values);
    setFields(values);
    setProblems(undefined);
  }
  const of = (input: ParameterInput, name: string) => (Object.hasOwn(input, name) ? (input[name] ?? "") : "");
  const inAddress = Object.fromEntries(
    filters.flatMap(({ name, type }) => {
      const problem = of(fields, name) === of(values, name) ? problemWithValue(type, of(values, name)) : undefined;
      return problem === undefined ? [] : [[name, problem]];
    }),
  );
  const changed = !sameValues(entered(fields), entered(values));

  const apply = () => {
    const resolved = resolveParameters(filters, fields);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok && changed) {
      onApply(fields);
    }
  };

  return (
    <div className={styles.bar}>
      <ParameterInputs
        label="Filters"
        parameters={filters}
        values={fields}
        onChange={setFields}
        problems={problems ?? inAddress}
        onSubmit={apply}
        actions={
          <>
            <Button type="submit" variant={changed ? "primary" : "secondary"}>Apply</Button>
            {/* It stays, so that the keyboard does not lose its place. */}
            <Button
              variant="quiet"
              aria-disabled={!changed && Object.keys(values).length === 0}
              onClick={() => {
                setFields({});
                setProblems(undefined);
                if (Object.keys(values).length > 0) {
                  onApply({});
                }
              }}
            >
              Reset
            </Button>
          </>
        }
      />
    </div>
  );
}
