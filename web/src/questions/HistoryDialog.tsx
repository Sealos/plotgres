import type { HistoryEntry, QuestionKind } from "../api/types";
import { PagedView } from "../app/PagedView";
import { type HistoryPage, RunFacts } from "../runs/history";
import { Dialog, EmptyState } from "../ui";
import { withoutExplain } from "./explain";
import styles from "./HistoryDialog.module.css";

export interface PastQuery {
  sql: string;
  connectionId: string | undefined;
  kind: QuestionKind | null;
  /** The question that ran, if it was a saved one. */
  questionId: string | undefined;
}

interface HistoryDialogProps {
  open: boolean;
  onClose: () => void;
  /** Absent for people who may not write SQL, and so can only look. */
  onChoose: ((query: PastQuery) => void) | undefined;
  /** What choosing one does, if that is not what people expect. */
  explanation?: string | undefined;
}

/** The queries that this person ran, newest first, to continue with one of them. */
export function HistoryDialog({ open, onClose, ...props }: HistoryDialogProps) {
  return (
    <Dialog open={open} wide title="Your recent queries" onClose={onClose}>
      <History {...props} />
    </Dialog>
  );
}

function History({ onChoose, explanation }: Omit<HistoryDialogProps, "open" | "onClose">) {
  return (
    <PagedView<HistoryPage, HistoryEntry>
      path="/api/executions"
      itemsOf={({ executions }) => executions.filter(({ sql }) => sql !== null)}
      loading="Loading your queries"
      failed="Your queries could not be loaded"
      more="Show older ones"
    >
      {(entries, complete) => (
        <>
          {explanation !== undefined && onChoose !== undefined && <p>{explanation}</p>}
          {entries.length === 0 && complete && <EmptyState title="No queries yet">What you run appears here.</EmptyState>}
          <ul className={styles.list} aria-label="Queries">
            {entries.map((entry) => {
              const query = withoutExplain(entry.sql ?? "");
              const content = (
                <>
                  <code className={styles.sql}>{query.sql}</code>
                  <span className={styles.facts}><RunFacts entry={entry} explained={query.explained} /></span>
                </>
              );
              const { connection, kind, question } = entry;
              return (
                <li key={entry.id}>
                  {onChoose === undefined ? (
                    <div>{content}</div>
                  ) : (
                    <button
                      type="button"
                      onClick={() => { onChoose({ sql: query.sql, connectionId: connection?.id, kind, questionId: question?.id }); }}
                    >
                      {content}
                    </button>
                  )}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </PagedView>
  );
}
