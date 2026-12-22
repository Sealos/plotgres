import { useState } from "react";

import { Button, type SelectOption } from "../ui";
import styles from "./LevelField.module.css";

interface LevelFieldProps<Value extends string> {
  /** Whose access it is and to what, such as "access of Ada". */
  label: string;
  value: Value;
  options: readonly (SelectOption & { value: Value })[];
  pending: boolean;
  onChange: (value: Value) => void;
}

/** Nothing changes until it is applied: the arrow keys alone already choose another level. */
export function LevelField<Value extends string>({ label, value, options, pending, onChange }: LevelFieldProps<Value>) {
  const [chosen, setChosen] = useState(value);
  return (
    <span className={styles.change}>
      <select
        aria-label={label.charAt(0).toUpperCase() + label.slice(1)}
        className={styles.level}
        value={chosen}
        onChange={(event) => { setChosen(event.target.value as Value); }}
      >
        {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
      </select>
      {chosen !== value && (
        <Button pending={pending} aria-label={`Change the ${label}`} onClick={() => { onChange(chosen); }}>
          Change
        </Button>
      )}
    </span>
  );
}
