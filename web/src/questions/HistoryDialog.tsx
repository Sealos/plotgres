import type { HistoryEntry } from "../api/types";
import { PagedView } from "../app/PagedView";
import { type HistoryPage, RunFacts } from "../runs/history";
import { Dialog, EmptyState } from "../ui";
import { withoutExplain } from "./explain";
import styles from "./HistoryDialog.module.css";

interface HistoryDialogProps {
  open: boolean;
  onClose: () => void;
  onChoose: (query: { sql: string; connectionId: string | undefined }) => void;
  /** Whether choosing one replaces SQL that is not saved. */
  replaces: boolean;
}

/** The queries that this person ran, newest first, to continue with one of them. */
export function HistoryDialog({ open, onClose, ...props }: HistoryDialogProps) {
  return (
    <Dialog open={open} wide title="Your recent queries" onClose={onClose}>
      <History {...props} />
    </Dialog>
  );
}

function History({ onChoose, replaces }: Omit<HistoryDialogProps, "open" | "onClose">) {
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
          {replaces && <p>Choosing one replaces the SQL in the editor, which is not saved.</p>}
          {entries.length === 0 && complete && <EmptyState title="No queries yet">What you run appears here.</EmptyState>}
          <ul className={styles.list} aria-label="Queries">
            {entries.map((entry) => {
              const query = withoutExplain(entry.sql ?? "");
              return (
                <li key={entry.id}>
                  <button type="button" onClick={() => { onChoose({ sql: query.sql, connectionId: entry.connection?.id }); }}>
                    <code className={styles.sql}>{query.sql}</code>
                    <span className={styles.facts}><RunFacts entry={entry} explained={query.explained} /></span>
                  </button>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </PagedView>
  );
}
