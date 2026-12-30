import styles from "../editor/Parameters.module.css";
import { Button, Icon } from "../ui";
import { type Definition, isUnfinished, missingIn } from "./definition";
import { partName } from "./words";

/** Says above the rows which filters they do not have, also while the panel with the filters is not there. */
export function UnfinishedFilters({
  definition,
  isHeld,
  hasRows,
  onGoTo,
}: {
  definition: Definition;
  /** Whether the rows are still those with the value from before. */
  isHeld: boolean;
  /** Whether there are rows to speak of. */
  hasRows: boolean;
  onGoTo: (part: string) => void;
}) {
  const waiting = definition.filters.flatMap((filter, index) => {
    const part = `filters[${String(index)}]`;
    return isUnfinished(filter) ? [{ part, name: partName(part, definition), needs: missingIn(filter) }] : [];
  });
  const [first] = waiting;
  if (first === undefined) {
    return null;
  }
  const names = waiting.map(({ name, needs }) => `${name}, which needs ${needs}`).join(", and ");
  const them = waiting.length === 1 ? "it" : "them";
  return (
    <div className={styles.missing} role="note">
      <Icon name="warning" size={14} />
      <div>
        <p>
          {`Not applied: ${names}. `}
          {!hasRows
            ? ""
            : isHeld
              ? `These rows are from before. Press Run to see them without ${them}.`
              : `These rows are not filtered by ${them}.`}{" "}
          <Button
            variant="quiet"
            onClick={() => {
              onGoTo(first.part);
            }}
          >
            Go to the filter
          </Button>
        </p>
      </div>
    </div>
  );
}
