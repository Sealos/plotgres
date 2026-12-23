import { cx, Icon } from "../ui";
import styles from "./PublicPlaces.module.css";
import { isShown, type PublicStatus, statusWords } from "./publicTables";

/** Beside the name of a table. `text` replaces the words, for something that has tables. */
export function PublicMark({ status, text }: { status: PublicStatus; text?: string | undefined }) {
  if (status === "no" || status === "unknown") {
    return null;
  }
  const words = text ?? statusWords[status];
  return (
    <span className={isShown(status) ? styles.public : styles.maybe} title={words.charAt(0).toUpperCase() + words.slice(1)}>
      {isShown(status) ? <Icon name={status === "yes" ? "public" : "expand"} size={13} /> : <span aria-hidden="true">?</span>}
      <span className="visually-hidden">, {words}</span>
    </span>
  );
}

/** While the answer is on its way, no table has a mark, and this says that it means nothing. */
export const PublicLookup = () => <p className={cx(styles.notice, styles.late)}>Looking for tables that public links use.</p>;
