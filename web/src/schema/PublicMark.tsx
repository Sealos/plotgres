import { cx, Icon } from "../ui";
import styles from "./PublicPlaces.module.css";
import { isShown, type PublicStatus, schemaWords, statusWords } from "./publicTables";

/** Beside the name of a table, or of a schema with tables. */
export function PublicMark({ status, ofSchema = false }: { status: PublicStatus; ofSchema?: boolean }) {
  if (status === "no" || status === "unknown") {
    return null;
  }
  const words = (ofSchema ? schemaWords : statusWords)[status];
  return (
    <span
      className={isShown(status) ? styles.public : styles.maybe}
      title={words.charAt(0).toUpperCase() + words.slice(1)}
    >
      {isShown(status) && <Icon name={status === "yes" ? "public" : "expand"} size={13} />}
      {status !== "yes" && status !== "embedded" && (
        <span aria-hidden="true" className={styles.maybe}>
          ?
        </span>
      )}
      <span className="visually-hidden">, {words}</span>
    </span>
  );
}

/** While the answer is on its way, no table has a mark, and this says that it means nothing. */
export const PublicLookup = () => (
  <p className={cx(styles.notice, styles.late)}>Looking for tables that public links use.</p>
);
