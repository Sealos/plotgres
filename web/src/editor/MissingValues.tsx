import type { ResultSet } from "../results/resultSet";
import { labelOf, type ParameterDeclaration, type ParameterType } from "../sql/parameters";
import { Button, Icon } from "../ui";
import styles from "./Parameters.module.css";

/** The names of the types in SQL. */
const sqlTypes: Record<ParameterType, string> = {
  text: "text", integer: "bigint", number: "numeric", boolean: "boolean", date: "date", timestamp: "timestamptz", uuid: "uuid",
};

/** No rows, or a single one that counted and added up nothing. */
const isNothing = (result: ResultSet) =>
  result.rowCount === 0 || (result.rowCount === 1 && result.columns.every((_, column) => ["0", null].includes(result.value(0, column))));

/** The condition that holds for every row while there is no value. */
export const conditionFor = ({ name, type }: ParameterDeclaration) => {
  const value = `{{${name}}}::${sqlTypes[type]}`;
  return `(${value} IS NULL OR your_column ${type === "date" || type === "timestamp" ? ">=" : "="} ${value})`;
};

interface MissingValuesProps {
  declarations: readonly ParameterDeclaration[];
  /** Those that were sent with the query. */
  values: Readonly<Record<string, string | null>> | undefined;
  result: ResultSet | undefined;
  /** Makes a parameter required. Absent for people who cannot change the question. */
  onRequire?: ((name: string) => void) | undefined;
}

/** Says why a query found nothing if a parameter had no value, which looks like missing data otherwise. */
export function MissingValues({ declarations, values = {}, result, onRequire }: MissingValuesProps) {
  const missing = declarations.filter(({ name }) => values[name] === null);
  const [first] = missing;
  if (first === undefined || result === undefined || result.truncated || result.partial === true || !isNothing(result)) {
    return null;
  }
  const names = missing.map((parameter) => `“${labelOf(parameter)}”`).join(" and ");
  return (
    <div className={styles.missing} role="note">
      <Icon name="warning" size={14} />
      <div>
        <p>
          {`${names} ${missing.length === 1 ? "has no value, so it is NULL" : "have no value, so they are NULL"}. A comparison with NULL finds no rows. `}
          {onRequire === undefined ? "Enter a value and run again." : "Enter a value or set a default. If the condition should not count without a value, write it like this:"}
        </p>
        {onRequire !== undefined && (
          <>
            <code>{conditionFor(first)}</code>
            <p>Or let nobody run the question without it: <Button variant="quiet" onClick={() => { onRequire(first.name); }}>{`Make “${labelOf(first)}” required`}</Button></p>
          </>
        )}
      </div>
    </div>
  );
}
