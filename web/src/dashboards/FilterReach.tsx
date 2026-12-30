import { useId, useState } from "react";

import popoverStyles from "../editor/PeriodField.module.css";
import { cx } from "../ui";
import styles from "./FilterReach.module.css";
import type { Reach } from "./reach";

/** A longer name would take several lines below a field. */
const longestName = 30;

/** Below a filter that leaves out some of the cards: how many it changes, and which ones when somebody asks. */
export function FilterReach({ label, reach: { filtered, others } }: { label: string; reach: Reach }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  if (filtered.length === 0) {
    return "Does not filter any cards here";
  }
  const [first = ""] = others;
  if (others.length === 1 && first.length <= longestName) {
    return `All cards except ${first}`;
  }
  return (
    <>
      <button
        type="button"
        popoverTarget={id}
        aria-expanded={open}
        aria-controls={id}
        className={styles.button}
        style={{ anchorName: `--reach-${id}` }}
      >
        {`Filters ${String(filtered.length)} of ${String(filtered.length + others.length)} cards`}
      </button>
      <div
        id={id}
        popover="auto"
        role="group"
        aria-label={`Cards and ${label}`}
        className={cx(popoverStyles.popover, styles.cards)}
        style={{ positionAnchor: `--reach-${id}` }}
        onToggle={(event) => {
          setOpen(event.newState === "open");
        }}
      >
        {open && (
          <>
            <p>Not filtered by {label}</p>
            <Names names={others} />
            <p>Filtered</p>
            <Names names={filtered} />
          </>
        )}
      </div>
    </>
  );
}

const Names = ({ names }: { names: readonly string[] }) => (
  <ul>
    {names.map((name, index) => (
      <li key={index}>{name}</li>
    ))}
  </ul>
);
