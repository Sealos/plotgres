import type { AuditEvent } from "../api/types";
import { type Page, PagedView } from "../app/PagedView";
import { TimeAgo } from "../app/TimeAgo";
import { EmptyState, ListTable, Select, TextField } from "../ui";
import styles from "./activity.module.css";
import { describeChange, describeEvent, eventKinds, startOfDay } from "./audit";
import { PersonFilter } from "./PersonFilter";
import { useFilters, withQuery } from "./useFilters";

interface AuditPage extends Page {
  events: readonly AuditEvent[];
}

/** Who did something, also with the token of a program. */
const whoDid = ({ actor, token }: AuditEvent) =>
  token == null
    ? (actor?.name ?? "Not signed in")
    : actor === null
      ? `Service token ${token.name}`
      : `${actor.name}, with the token ${token.name}`;

/** Who did what, when and from where. */
export function AuditLog() {
  const { get, set } = useFilters();
  const [from, to] = [get("from"), get("to")];
  const path = withQuery("/api/audit-events", {
    user_id: get("person"),
    kind: get("kind"),
    from: startOfDay(from),
    to: startOfDay(to, 1), // The whole day.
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
          name="kind"
          label="What"
          value={get("kind")}
          onChange={(event) => {
            set("kind", event.target.value);
          }}
          options={[{ value: "", label: "Everything" }, ...eventKinds]}
        />
        <TextField
          name="from"
          label="From"
          type="date"
          max="9999-12-31"
          value={from}
          onChange={(event) => {
            set("from", event.target.value);
          }}
        />
        <TextField
          name="to"
          label="Until"
          type="date"
          max="9999-12-31"
          value={to}
          onChange={(event) => {
            set("to", event.target.value);
          }}
        />
      </div>
      <PagedView<AuditPage, AuditEvent>
        key={path}
        path={path}
        itemsOf={({ events }) => events}
        loading="Loading the audit log"
        failed="The audit log could not be loaded"
        more="Show older ones"
      >
        {(events) =>
          events.length === 0 ? (
            <EmptyState title="Nothing found">No entries match. Old entries are deleted after a while.</EmptyState>
          ) : (
            <ListTable
              label="Audit log"
              items={events}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "What",
                  cell: (event) => (
                    <>
                      <span className={styles.text}>{describeEvent(event)}</span>
                      {event.changes.length > 0 && (
                        <span className={styles.detail}>{event.changes.map(describeChange).join(", ")}</span>
                      )}
                      <span className={styles.phoneFacts}>
                        <span>{whoDid(event)}</span>
                        {event.ip_address !== null && <span>{event.ip_address}</span>}
                      </span>
                    </>
                  ),
                },
                { header: "Person", cell: whoDid, wideOnly: true },
                { header: "Address", cell: ({ ip_address }) => ip_address ?? "Unknown", wideOnly: true },
                { header: "When", cell: ({ occurred_at }) => <TimeAgo time={occurred_at} /> },
              ]}
            />
          )
        }
      </PagedView>
    </>
  );
}
