import { use, useEffect, useState } from "react";

import { withQuery } from "../activity/useFilters";
import type { HistoryEntry, QuestionKind } from "../api/types";
import { ConnectionsContext } from "../app/connections";
import { PagedView } from "../app/PagedView";
import { SearchField } from "../app/SearchField";
import { SqlText } from "../editor/SqlText";
import { type HistoryPage, RunFacts } from "../runs/history";
import { Dialog, EmptyState, Select } from "../ui";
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
    <Dialog open={open} wide loses={false} title="Your recent queries" onClose={onClose}>
      <History {...props} />
    </Dialog>
  );
}

/** How long somebody has to stop typing until the server is asked. */
const pause = 300;
/** The server refuses more. */
const longest = 200;

function History(props: Omit<HistoryDialogProps, "open" | "onClose">) {
  // Also those where this person may only look at tables now.
  const connections = use(ConnectionsContext)?.data?.connections ?? [];
  const [text, setText] = useState("");
  const [asked, setAsked] = useState("");
  const [connection, setConnection] = useState("");
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setAsked(text.trim().slice(0, longest));
    }, pause);
    return () => {
      window.clearTimeout(timer);
    };
  }, [text]);
  const path = withQuery("/api/executions", { q: asked, connection_id: connection });
  return (
    <>
      <div className={styles.filters}>
        <SearchField label="Search SQL and questions" value={text} onChange={setText} autoFocus />
        {connections.length > 1 && (
          <Select
            name="connection"
            label="Connection"
            value={connection}
            onChange={(event) => {
              setConnection(event.target.value);
            }}
            options={[
              { value: "", label: "Every connection" },
              ...connections.map(({ id, name }) => ({ value: id, label: name })),
            ]}
          />
        )}
      </div>
      <div className={styles.found}>
        <Found key={path} {...props} path={path} searching={path.includes("?")} />
      </div>
    </>
  );
}

function Found({
  onChoose,
  explanation,
  path,
  searching,
}: Pick<HistoryDialogProps, "onChoose" | "explanation"> & { path: string; searching: boolean }) {
  return (
    <PagedView<HistoryPage, HistoryEntry>
      path={path}
      itemsOf={({ executions }) => executions.filter(({ sql }) => sql !== null)}
      loading="Loading your queries"
      failed="Your queries could not be loaded"
      more="Show older ones"
    >
      {(entries, complete) => (
        <>
          {explanation !== undefined && onChoose !== undefined && <p>{explanation}</p>}
          {entries.length === 0 && (
            <div role="status">
              {searching ? (
                <EmptyState title="Nothing found">
                  {complete
                    ? "None of your queries matches. Old ones are deleted after a while."
                    : "None of your newest queries matches. An older one might."}
                </EmptyState>
              ) : (
                complete && <EmptyState title="No queries yet">What you run appears here.</EmptyState>
              )}
            </div>
          )}
          <ul className={styles.list} aria-label="Queries">
            {entries.map((entry) => {
              const query = withoutExplain(entry.sql ?? "");
              const content = (
                <>
                  <code className={styles.sql}>
                    <SqlText text={query.sql} />
                  </code>
                  <span className={styles.facts}>
                    <RunFacts entry={entry} explained={query.explained} />
                  </span>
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
                      onClick={() => {
                        onChoose({ sql: query.sql, connectionId: connection?.id, kind, questionId: question?.id });
                      }}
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
