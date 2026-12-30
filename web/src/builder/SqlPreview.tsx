import { SqlText } from "../editor/SqlText";
import { Badge, Button, EmptyState, useToast } from "../ui";
import styles from "./SqlPreview.module.css";

interface SqlPreviewProps {
  /** Undefined while the question has problems. */
  sql: string | undefined;
  /** Opens it as a new question. Absent for people who may not write SQL here. */
  onContinue: (() => void) | undefined;
  hasParameters: boolean;
  /** Whether it is that of what is on the screen. */
  isCurrent: boolean;
}

/** The SQL that the server made from a question. */
export function SqlPreview({ sql, onContinue, hasParameters, isCurrent }: SqlPreviewProps) {
  const toast = useToast();
  if (sql === undefined) {
    return <EmptyState title="No SQL yet">It appears once the question has no problems.</EmptyState>;
  }
  return (
    <div className={styles.preview}>
      <div className={styles.bar}>
        <Button
          icon="copy"
          aria-disabled={!isCurrent}
          onClick={() => {
            if (!isCurrent) {
              return;
            }
            navigator.clipboard.writeText(sql).then(
              () => {
                toast("success", "The SQL was copied.");
              },
              () => {
                toast("error", "Your browser did not allow copying. Select the text instead.");
              },
            );
          }}
        >
          Copy
        </Button>
        {onContinue !== undefined && <Button onClick={onContinue}>Continue in SQL</Button>}
        <p>
          {!isCurrent ? (
            <Badge tone="warning">SQL of an earlier question</Badge>
          ) : onContinue === undefined ? (
            "This is what Plotgres asks the database."
          ) : (
            `This makes a new question, and this one stays as it is.${hasParameters ? " In SQL, every value that is asked for is required." : ""}`
          )}
        </p>
      </div>
      <pre tabIndex={0} role="group" aria-label="SQL">
        <SqlText text={sql} />
      </pre>
    </div>
  );
}
