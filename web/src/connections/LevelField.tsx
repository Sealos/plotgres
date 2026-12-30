import { useState } from "react";

import { settle } from "../app/late";
import { Button, type SelectOption } from "../ui";
import styles from "./LevelField.module.css";

interface LevelFieldProps<Value extends string> {
  /** Whose access it is and to what, such as "access of Ada". */
  label: string;
  value: Value;
  options: readonly (SelectOption & { value: Value })[];
  pending: boolean;
  /** Resolves with whether it was saved. */
  onChange: (value: Value) => Promise<boolean>;
}

/** Nothing changes until it is applied: the arrow keys alone already choose another level. */
export function LevelField<Value extends string>({ label, value, options, pending, onChange }: LevelFieldProps<Value>) {
  const [chosen, setChosen] = useState(value);
  const [known, setKnown] = useState(value);
  const [sent, setSent] = useState<Value>();
  if (known !== value) {
    // What was chosen while a change was saved stays.
    setKnown(value);
    setSent(undefined);
    setChosen(settle({ chosen }, { chosen: sent ?? known }, { chosen: value }).chosen);
  }
  return (
    <span className={styles.change}>
      <select
        aria-label={label.charAt(0).toUpperCase() + label.slice(1)}
        className={styles.level}
        value={chosen}
        onChange={(event) => {
          setChosen(event.target.value as Value);
        }}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
      {chosen !== value && (
        <Button
          pending={pending}
          aria-label={`Change the ${label}`}
          onClick={() => {
            setSent(chosen);
            void onChange(chosen).then((saved) => {
              if (!saved) {
                setSent(undefined);
              }
            });
          }}
        >
          Change
        </Button>
      )}
    </span>
  );
}
