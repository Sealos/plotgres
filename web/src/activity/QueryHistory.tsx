import type { HistoryEntry } from "../api/types";
import { useConnections } from "../app/connections";
import { PagedView } from "../app/PagedView";
import { TimeAgo } from "../app/TimeAgo";
import { type HistoryPage, StatusBadge, statusNames } from "../runs/history";
import { EmptyState, Select } from "../ui";
import { formatDuration } from "../workspace/execution";
import styles from "./activity.module.css";
import { PersonFilter } from "./PersonFilter";
import { QueryTable } from "./QueryTable";
import { useFilters, withChosen, withQuery } from "./useFilters";

/** The queries that everybody ran. */
export function QueryHistory() {
  const { get, set } = useFilters();
  const { data: connections } = useConnections();
  const connection = get("connection");
  const slowest = get("order") === "slowest";
  const path = withQuery("/api/executions/all", {
    user_id: get("person"),
    connection_id: connection,
    status: get("status"),
    order: slowest ? "slowest" : "",
  });
  return (
    <>
      <div className={styles.filters}>
        <PersonFilter
          value={get("person")}
          onChange={(id) => {
            set("person", id);
          }}
        />
        <Select
          name="connection"
          label="Connection"
          value={connection}
          onChange={(event) => {
            set("connection", event.target.value);
          }}
          options={[
            { value: "", label: "Every connection" },
            ...withChosen(
              connections?.connections.map(({ id, name }) => ({ value: id, label: name })),
              connection,
              "Unknown connection",
            ),
          ]}
        />
        <Select
          name="status"
          label="Status"
          value={get("status")}
          onChange={(event) => {
            set("status", event.target.value);
          }}
          options={[
            { value: "", label: "Every status" },
            ...Object.entries(statusNames).map(([value, label]) => ({ value, label })),
          ]}
        />
        <Select
          name="order"
          label="Order"
          value={slowest ? "slowest" : ""}
          onChange={(event) => {
            set("order", event.target.value);
          }}
          options={[
            { value: "", label: "Newest first" },
            { value: "slowest", label: "Slowest first" },
          ]}
        />
      </div>
      <PagedView<HistoryPage, HistoryEntry>
        key={path}
        path={path}
        itemsOf={({ executions }) => executions}
        loading="Loading the queries"
        failed="The queries could not be loaded"
        more={slowest ? "Show faster ones" : "Show older ones"}
      >
        {(entries) => (
          <QueryTable
            label="Queries"
            entries={entries}
            empty={
              <EmptyState title="Nothing found">
                No query fits this choice. Old ones are deleted after a while.
              </EmptyState>
            }
            columns={[
              { header: "Status", cell: ({ status }) => <StatusBadge status={status} /> },
              { header: "Duration", cell: ({ duration_ms }) => duration_ms !== null && formatDuration(duration_ms) },
              { header: "Started", cell: ({ started_at }) => <TimeAgo time={started_at} />, wideOnly: true },
            ]}
          />
        )}
      </PagedView>
    </>
  );
}
