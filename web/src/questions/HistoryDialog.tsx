import { useState } from "react";

import { toApiError } from "../api/failures";
import type { ExecutionStatus, HistoryEntry, QuestionKind } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { useSession } from "../session/session";
import { Badge, Button, Dialog, EmptyState, useToast } from "../ui";
import { formatDuration } from "../workspace/execution";
import { withoutExplain } from "./explain";
import styles from "./HistoryDialog.module.css";

interface Page {
  executions: readonly HistoryEntry[];
  next_before: string | null;
}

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

const statusNames: Record<ExecutionStatus, string> = {
  running: "Running",
  succeeded: "Succeeded",
  failed: "Failed",
  canceled: "Cancelled",
  timed_out: "Timed out",
  interrupted: "Interrupted",
};

/** The queries that this person ran, newest first, to continue with one of them. */
export function HistoryDialog({ open, onClose, ...props }: HistoryDialogProps) {
  return (
    <Dialog open={open} wide title="Your recent queries" onClose={onClose}>
      <History {...props} />
    </Dialog>
  );
}

function History({ onChoose, explanation }: Omit<HistoryDialogProps, "open" | "onClose">) {
  const { api } = useSession();
  const toast = useToast();
  const newest = useResource<Page>("/api/executions");
  const [older, setOlder] = useState<readonly Page[]>([]);
  const [pending, setPending] = useState(false);

  async function loadOlder(before: string) {
    setPending(true);
    try {
      const page = await api.request<Page>(`/api/executions?before=${encodeURIComponent(before)}`);
      setOlder((pages) => [...pages, page]);
    } catch (error) {
      toast("error", `Older queries could not be loaded. ${toApiError(error).message}`);
    } finally {
      setPending(false);
    }
  }

  return (
    <ResourceView resource={newest} loading="Loading your queries" failed="Your queries could not be loaded">
      {(first) => {
        const pages = [first, ...older];
        const entries = pages.flatMap(({ executions }) => executions).filter(({ sql }) => sql !== null);
        const next = pages.at(-1)?.next_before ?? null;
        return (
          <>
            {explanation !== undefined && onChoose !== undefined && <p>{explanation}</p>}
            {entries.length === 0 && next === null && <EmptyState title="No queries yet">What you run appears here.</EmptyState>}
            <ul className={styles.list} aria-label="Queries">
              {entries.map(({ id, sql, kind, status, started_at, duration_ms, row_count, connection, question }) => {
                const query = withoutExplain(sql ?? "");
                const entry = (
                    <>
                      <code className={styles.sql}>{query.sql}</code>
                      <span className={styles.facts}>
                        <Badge tone={status === "succeeded" ? "success" : status === "running" || status === "canceled" ? "neutral" : "danger"}>
                          {statusNames[status]}
                        </Badge>
                        {query.explained && <Badge>Plan</Badge>}
                        <TimeAgo time={started_at} />
                        {duration_ms !== null && <span>{formatDuration(duration_ms)}</span>}
                        {row_count !== null && !query.explained && (
                          <span>{`${row_count.toLocaleString("en")} ${row_count === 1 ? "row" : "rows"}`}</span>
                        )}
                        {connection !== null && <span>{connection.name}</span>}
                        {question !== null && <span>{question.name}</span>}
                      </span>
                    </>
                );
                return (
                  <li key={id}>
                    {onChoose === undefined ? (
                      <div>{entry}</div>
                    ) : (
                      <button type="button" onClick={() => { onChoose({ sql: query.sql, connectionId: connection?.id, kind, questionId: question?.id }); }}>{entry}</button>
                    )}
                  </li>
                );
              })}
            </ul>
            {next !== null && (
              <div><Button pending={pending} onClick={() => { void loadOlder(next); }}>Show older ones</Button></div>
            )}
          </>
        );
      }}
    </ResourceView>
  );
}
