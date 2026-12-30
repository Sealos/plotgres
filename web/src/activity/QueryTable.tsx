import { type ReactNode, useEffect, useRef, useState } from "react";
import { Link } from "react-router";

import type { HistoryEntry } from "../api/types";
import { exactTime } from "../app/time";
import { TimeAgo } from "../app/TimeAgo";
import { SqlText } from "../editor/SqlText";
import { withoutExplain } from "../questions/explain";
import { statusNames } from "../runs/history";
import { Badge, Dialog, type ListColumn, ListTable } from "../ui";
import { formatDuration } from "../workspace/execution";
import styles from "./activity.module.css";

/** Why there is no SQL. Whoever may see it depends on the access, also for administrators whose role just changed. */
const hidden = "The SQL is hidden, because your access does not allow you to see it.";
/** Visitors can run very many queries, so the history does not repeat their SQL. */
const ofVisitor = ({ question, question_version, embedded }: HistoryEntry) => {
  const who = embedded === true ? "A visitor of another site" : "A visitor with a public link";
  return question === null || typeof question_version !== "number"
    ? `${who} ran it. The history does not keep the SQL of visitors.`
    : `${who} ran it. The history does not keep the SQL of visitors: it is that of version ${String(question_version)} of the question.`;
};

const ofRefresh = ({ question, question_version }: HistoryEntry) =>
  `A dashboard ran it because it refreshes by itself. ${
    question === null || typeof question_version !== "number"
      ? "The history does not keep the SQL of these."
      : `The history does not keep the SQL of these: it is that of version ${String(question_version)} of the question.`
  }`;

/** Who ran a query. A service token is no person. */
export const whoRan = ({ user, token, looked_as }: HistoryEntry) =>
  user === null
    ? `the service token ${token?.name ?? ""}`
    : looked_as == null
      ? user.name
      : `${user.name}, who saw Plotgres as ${looked_as.name}`;

interface QueryTableProps {
  label: string;
  entries: readonly HistoryEntry[];
  /** After the query, the person and the connection. */
  columns: readonly ListColumn<HistoryEntry>[];
  /** Shown if there are none. */
  empty: ReactNode;
}

/** Queries with the person and the connection. Pressing one shows all of it. */
export function QueryTable({ label, entries, columns, empty }: QueryTableProps) {
  const [shown, setShown] = useState<HistoryEntry>();
  const region = useRef<HTMLDivElement>(null);
  const wasOpen = useRef(false);
  useEffect(() => {
    // The query can have left the list while its details were open, and its button with it.
    if (wasOpen.current && shown === undefined && document.activeElement === document.body) {
      region.current?.focus();
    }
    wasOpen.current = shown !== undefined;
  }, [shown]);
  return (
    <div ref={region} tabIndex={-1} className={styles.region}>
      {entries.length === 0 ? (
        empty
      ) : (
        <ListTable
          label={label}
          items={entries}
          keyOf={({ id }) => id}
          columns={[
            {
              header: "Query",
              cell: (entry) => (
                <QueryCell
                  entry={entry}
                  onOpen={() => {
                    setShown(entry);
                  }}
                />
              ),
            },
            { header: "Person", cell: ({ user }) => user?.name ?? "Service token", wideOnly: true },
            { header: "Connection", cell: ({ connection }) => connection?.name ?? "Deleted", wideOnly: true },
            ...columns,
          ]}
        />
      )}
      <Dialog
        open={shown !== undefined}
        wide
        title="Query"
        onClose={() => {
          setShown(undefined);
        }}
      >
        {shown !== undefined && <Details entry={shown} />}
      </Dialog>
    </div>
  );
}

function QueryCell({
  entry: {
    sql,
    user,
    token,
    connection,
    question,
    started_at,
    scheduled,
    public: isPublic,
    embedded,
    for_list: isForList,
    refreshed,
    looked_as: lookedAs,
  },
  onOpen,
}: {
  entry: HistoryEntry;
  onOpen: () => void;
}) {
  const query = sql === null ? undefined : withoutExplain(sql);
  return (
    <>
      <button type="button" className={styles.query} aria-haspopup="dialog" onClick={onOpen}>
        {query === undefined ? (
          isPublic === true ? (
            "Query of a visitor"
          ) : refreshed === true ? (
            "Refresh of a dashboard"
          ) : (
            "SQL hidden"
          )
        ) : (
          <code>
            <SqlText text={query.sql} />
          </code>
        )}
      </button>
      {query?.explained === true && <Badge>Plan</Badge>}
      {scheduled === true && <Badge>Scheduled</Badge>}
      {isPublic === true && <Badge>{embedded === true ? "Other site" : "Public link"}</Badge>}
      {lookedAs != null && <Badge>As {lookedAs.name}</Badge>}
      {isForList === true && <Badge>List of values</Badge>}
      {token != null && <Badge>Token {token.name}</Badge>}
      {question !== null && <span className={styles.detail}>{question.name}</span>}
      <span className={styles.phoneFacts}>
        <span>{user?.name ?? "Service token"}</span>
        {connection !== null && <span>{connection.name}</span>}
        <TimeAgo time={started_at} />
      </span>
    </>
  );
}

function Details({ entry }: { entry: HistoryEntry }) {
  const { sql, sql_cut, user, token, connection, question, status, sqlstate, started_at, duration_ms, row_count } =
    entry;
  const facts: [string, ReactNode][] = [
    ["Person", user?.name ?? "None"],
    ...(token == null ? [] : [["Token", token.name] satisfies [string, ReactNode]]),
    ...(entry.looked_as == null ? [] : [["Saw Plotgres as", entry.looked_as.name] satisfies [string, ReactNode]]),
    ["Connection", connection?.name ?? "Deleted"],
    ...(question === null
      ? []
      : [
          [
            "Question",
            <Link key="question" to={`/questions/${question.id}`}>
              {question.name}
            </Link>,
          ] satisfies [string, ReactNode],
        ]),
    ["Status", sqlstate === null ? statusNames[status] : `${statusNames[status]}, SQLSTATE ${sqlstate}`],
    ["Started", exactTime(started_at)],
    ...(duration_ms === null ? [] : [["Duration", formatDuration(duration_ms)] satisfies [string, ReactNode]]),
    ...(row_count === null ? [] : [["Rows", row_count.toLocaleString("en")] satisfies [string, ReactNode]]),
  ];
  return (
    <>
      <dl className={styles.facts}>
        {facts.map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      {sql === null ? (
        <p>{entry.public === true ? ofVisitor(entry) : entry.refreshed === true ? ofRefresh(entry) : hidden}</p>
      ) : (
        <pre className={styles.sql} tabIndex={0} role="region" aria-label="SQL">
          <SqlText text={withoutExplain(sql).sql} />
        </pre>
      )}
      {entry.for_list === true && (
        <p>It read the values of a list from which people choose. They do not find it among their own queries.</p>
      )}
      {sql_cut && <p>This is only the beginning of the SQL.</p>}
    </>
  );
}
