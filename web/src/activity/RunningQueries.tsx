import { useRef, useState } from "react";

import { describeError, toApiError } from "../api/failures";
import type { HistoryEntry } from "../api/types";
import { useResource } from "../api/useResource";
import { holdFocus } from "../app/late";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { useAutoRefresh } from "../dashboards/useAutoRefresh";
import type { HistoryPage } from "../runs/history";
import { useSession } from "../session/session";
import { Button, EmptyState, useToast } from "../ui";
import styles from "./activity.module.css";
import { QueryTable, whoRan } from "./QueryTable";

const refreshSeconds = 5;

/** The queries that run now, on every instance, with a button to stop each one. */
export function RunningQueries() {
  const { api } = useSession();
  const toast = useToast();
  const running = useResource<HistoryPage>("/api/executions/all?status=running&order=oldest");
  const { loading, reload, fail } = running;
  const [asked, setAsked] = useState<ReadonlySet<string>>(new Set());
  const [cancelled, setCancelled] = useState<ReadonlySet<string>>(new Set());
  const region = useRef<HTMLDivElement>(null);
  useAutoRefresh({ seconds: refreshSeconds, busy: loading, refresh: reload });

  const cancel = async (entry: HistoryEntry) => {
    const { id } = entry;
    const moveFocus = holdFocus();
    const ended = (message: string) => {
      setCancelled((ids) => new Set(ids).add(id));
      toast("success", message);
      moveFocus(region.current); // The button goes away.
    };
    setAsked((ids) => new Set(ids).add(id));
    try {
      await api.request(`/api/executions/${id}/cancel`, { method: "POST" });
      ended(`The query of ${whoRan(entry)} is being cancelled.`);
    } catch (error) {
      const failure = toApiError(error);
      if (failure.status === 404) {
        ended(`The query of ${whoRan(entry)} had already ended.`);
      } else {
        toast("error", `The query was not cancelled. ${describeError(error)}`);
        if (failure.status === 403) {
          fail(failure);
          return;
        }
      }
    }
    setAsked((ids) => new Set([...ids].filter((each) => each !== id)));
    reload();
  };

  return (
    <div ref={region} tabIndex={-1} className={styles.region}>
      <p className={styles.note}>{`The oldest first. Refreshed every ${String(refreshSeconds)} seconds.`}</p>
      <ResourceView
        resource={running}
        loading="Loading the running queries"
        failed="The running queries could not be loaded"
      >
        {({ executions }) => (
          <QueryTable
            label="Running queries"
            entries={executions}
            empty={
              <EmptyState title="Nothing is running">Queries appear here while the database works on them.</EmptyState>
            }
            columns={[
              { header: "Started", cell: ({ started_at }) => <TimeAgo time={started_at} />, wideOnly: true },
              {
                header: "Actions",
                cell: (entry) =>
                  cancelled.has(entry.id) ? (
                    "Cancelling"
                  ) : (
                    <Button
                      icon="stop"
                      aria-label={`Cancel the query of ${whoRan(entry)}`}
                      pending={asked.has(entry.id)}
                      onClick={() => {
                        void cancel(entry);
                      }}
                    >
                      Cancel
                    </Button>
                  ),
              },
            ]}
          />
        )}
      </ResourceView>
    </div>
  );
}
