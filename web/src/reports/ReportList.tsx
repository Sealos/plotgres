import { useState } from "react";
import { Link } from "react-router";

import { type Page, PagedView } from "../app/PagedView";
import styles from "../schedules/owned.module.css";
import { nextColumn, ownerColumn } from "../schedules/ownedColumns";
import { useOwnedActions } from "../schedules/useOwnedActions";
import { describeSchedule, describeTime } from "../schedules/words";
import { useSession } from "../session/session";
import { describeRecipient } from "../settings/deliveries";
import { Badge, cx, Dialog, EmptyState, type ListColumn, ListTable, MenuItem } from "../ui";
import type { Report, ReportRun, ReportRunDetails } from "./types";
import { describeMessages, describeOmission, describeRun, outcomeOf } from "./words";

interface ReportListProps<Item extends Report> {
  reports: readonly Item[];
  /** Whether each one says of which dashboard it is, and has a column for whose it is. */
  isWhole?: boolean;
  onEdit: (report: Item) => void;
  onChanged: () => void;
}

/** Reports with what became of their last run, and what can be done with each. */
export function ReportList<Item extends Report>({
  reports,
  isWhole = false,
  onEdit,
  onChanged,
}: ReportListProps<Item>) {
  const { user } = useSession();
  const [history, setHistory] = useState<Item>();
  const isAdministrator = user.role === "administrator";
  const { menu, dialogs } = useOwnedActions<Item>({
    kind: "report",
    again: "is sent again.",
    lost: <p>Its history is deleted too, and it is no longer sent. This cannot be undone.</p>,
    onChanged,
  });

  const columns: ListColumn<Item>[] = [
    {
      header: "Name",
      cell: ({ name, dashboard, schedule, destinations, owner, paused }) => (
        <>
          {isWhole && dashboard !== null ? <Link to={`/dashboards/${dashboard.id}`}>{name}</Link> : name}
          {isWhole && dashboard === null && (
            <span className={styles.detail}>
              {paused?.by === "archive"
                ? "Its dashboard is in the archive"
                : "You have no access to its dashboard any more"}
            </span>
          )}
          {isWhole && dashboard !== null && dashboard.name !== name && (
            <span className={styles.detail}>{`Of ${dashboard.name}`}</span>
          )}
          <span className={styles.detail}>{describeSchedule(schedule)}</span>
          <span className={styles.detail}>{`To ${destinations.map(describeRecipient).join(", ")}`}</span>
          {isWhole && isAdministrator && <span className={cx(styles.detail, styles.phoneOnly)}>{owner.name}</span>}
          {!isWhole && owner.id !== user.id && <span className={styles.detail}>{`Belongs to ${owner.name}`}</span>}
        </>
      ),
    },
    {
      header: "Last time",
      cell: ({ last_run: run, paused }) => (
        <>
          {run === null ? (
            "Not sent yet"
          ) : (
            <>
              <Outcome run={run} />
              <span className={styles.detail}>{describeTime(run.ran_at)}</span>
            </>
          )}
          {paused !== null && <span className={cx(styles.detail, styles.phoneOnly)}>{`Paused. ${paused.reason}`}</span>}
        </>
      ),
    },
    ...(isWhole && isAdministrator ? [ownerColumn<Item>()] : []),
    nextColumn("Next time"),
    {
      header: "Actions",
      headerHidden: true,
      cell: (report) =>
        menu(report, (isOwner) => (
          <>
            {isOwner && report.dashboard !== null && (
              <MenuItem
                onSelect={() => {
                  onEdit(report);
                }}
              >
                Edit
              </MenuItem>
            )}
            <MenuItem
              onSelect={() => {
                setHistory(report);
              }}
            >
              History
            </MenuItem>
          </>
        )),
    },
  ];

  return (
    <>
      <ListTable label="Reports" items={reports} keyOf={({ id }) => id} columns={columns} />
      <Dialog
        open={history !== undefined}
        wide
        title={`History of ${history?.name ?? ""}`}
        onClose={() => {
          setHistory(undefined);
        }}
      >
        {history !== undefined && <History id={history.id} />}
      </Dialog>
      {dialogs}
    </>
  );
}

function Outcome({ run }: { run: ReportRun }) {
  const { name, tone } = outcomeOf(run);
  return (
    <>
      <Badge tone={tone}>{name}</Badge>
      {describeRun(run).map((text) => (
        <span key={text} className={styles.detail}>
          {text}
        </span>
      ))}
    </>
  );
}

function History({ id }: { id: string }) {
  return (
    <PagedView<Page & { runs: readonly ReportRunDetails[] }, ReportRunDetails>
      path={`/api/reports/${id}/runs`}
      itemsOf={({ runs }) => runs}
      loading="Loading the history"
      failed="The history could not be loaded"
      more="Show older ones"
    >
      {(runs) =>
        runs.length === 0 ? (
          <EmptyState title="Not sent yet">Each time appears here. Old ones are deleted after a while.</EmptyState>
        ) : (
          <ListTable
            label="Runs"
            items={runs}
            keyOf={({ id: run }) => run}
            columns={[
              { header: "Time", cell: ({ ran_at: at }) => describeTime(at) },
              {
                header: "Result",
                cell: (run) => (
                  <>
                    <Outcome run={run} />
                    {run.omitted.map((omission, index) => (
                      <span key={index} className={styles.detail}>
                        {describeOmission(omission)}
                      </span>
                    ))}
                  </>
                ),
              },
              {
                header: "Messages",
                cell: (run) =>
                  describeMessages(run).map((text) => (
                    <span key={text} className={styles.detail}>
                      {text}
                    </span>
                  )),
              },
            ]}
          />
        )
      }
    </PagedView>
  );
}
