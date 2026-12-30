import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import { type Page, PagedView } from "../app/PagedView";
import styles from "../schedules/owned.module.css";
import { nextColumn, ownerColumn } from "../schedules/ownedColumns";
import { useOwnedActions } from "../schedules/useOwnedActions";
import { describeSchedule, describeTime } from "../schedules/words";
import { useSession } from "../session/session";
import { Button, cx, Dialog, EmptyState, type ListColumn, ListTable, MenuItem, useToast } from "../ui";
import { StateBadge } from "./StateBadge";
import type { Alert, AlertInput, CheckWithMessages } from "./types";
import { checkLatest, keepFirst, describeCondition, describeMessages, describeRead, describeState } from "./words";

const mutes = [
  { hours: 1, label: "Mute for an hour" },
  { hours: 24, label: "Mute for a day" },
  { hours: 168, label: "Mute for a week" },
];

interface AlertListProps {
  alerts: readonly Alert[];
  /** Whether each one says on which question it is, and has a column for whose it is. */
  isWhole?: boolean;
  onEdit: (alert: Alert) => void;
  onChanged: () => void;
}

/** Alerts with their states and what can be done with each. */
export function AlertList({ alerts, isWhole = false, onEdit, onChanged }: AlertListProps) {
  const { api, user } = useSession();
  const [history, setHistory] = useState<Alert>();
  const isAdministrator = user.role === "administrator";
  const { change, menu, dialogs, pathOf } = useOwnedActions<Alert>({
    kind: "alert",
    again: "is checked again.",
    lost: <p>Its history is deleted too, and it sends no more messages. This cannot be undone.</p>,
    onChanged,
  });

  const toast = useToast();
  const [turning, setTurning] = useState<string>();
  /** Answers which row is meant by an alert that reads the oldest one. */
  async function choose(alert: Alert, body: AlertInput, done: string) {
    setTurning(alert.id);
    try {
      await api.request(`/api/alerts/${alert.id}`, { method: "PUT", body });
      toast("success", `${alert.name} ${done}`);
      onChanged();
    } catch (error) {
      toast("error", `The alert was not changed. ${describeError(error)}`);
    }
    setTurning(undefined);
  }

  const own = (alert: Alert) => (isOwner: boolean) => {
    const mute = `${pathOf(alert)}/mute`;
    return (
      <>
        {isOwner && alert.question !== null && (
          <MenuItem
            onSelect={() => {
              onEdit(alert);
            }}
          >
            Edit
          </MenuItem>
        )}
        <MenuItem
          onSelect={() => {
            setHistory(alert);
          }}
        >
          History
        </MenuItem>
        {isOwner &&
          (alert.muted_until === null ? (
            mutes.map(({ hours, label }) => (
              <MenuItem
                key={hours}
                onSelect={() => {
                  void change(alert, mute, "is muted.", {
                    until: new Date(Date.now() + hours * 3_600_000).toISOString(),
                  });
                }}
              >
                {label}
              </MenuItem>
            ))
          ) : (
            <MenuItem
              onSelect={() => {
                void change(alert, mute, "sends messages again.", { until: null });
              }}
            >
              Unmute
            </MenuItem>
          ))}
      </>
    );
  };

  const columns: ListColumn<Alert>[] = [
    {
      header: "Name",
      cell: (alert) => {
        const {
          name,
          condition,
          titles = {},
          oldest_by: oldest = null,
          first_row_meant: isMeant = false,
          schedule,
          question,
          owner,
          paused,
        } = alert;
        return (
          <>
            {isWhole && question !== null ? <Link to={`/questions/${question.id}`}>{name}</Link> : name}
            {isWhole && (
              <span className={styles.detail}>
                {question === null
                  ? paused?.by === "archive"
                    ? "Its question is in the archive"
                    : "You have no access to its question any more"
                  : `On ${question.name}`}
              </span>
            )}
            <span className={styles.detail}>{describeCondition(condition, titles)}</span>
            {oldest !== null && !isMeant && (
              <span className={cx(styles.detail, styles.warning)}>
                {`The first row was the oldest one by ${titles[oldest] ?? oldest}.`}
                {owner.id === user.id && question !== null && (
                  <>
                    {" "}
                    <Button
                      variant="quiet"
                      aria-label={`Check the latest row for ${name}`}
                      pending={turning === alert.id}
                      onClick={() => {
                        void choose(alert, checkLatest(alert, oldest), "checks the latest row from now on.");
                      }}
                    >
                      Check the latest row
                    </Button>{" "}
                    <Button
                      variant="quiet"
                      aria-label={`Keep the first row for ${name}`}
                      disabled={turning === alert.id}
                      onClick={() => {
                        void choose(alert, keepFirst(alert), "goes on with the first row.");
                      }}
                    >
                      Keep the first row
                    </Button>
                  </>
                )}
              </span>
            )}
            <span className={styles.detail}>{describeSchedule(schedule)}</span>
            {isWhole && isAdministrator && <span className={cx(styles.detail, styles.phoneOnly)}>{owner.name}</span>}
            {!isWhole && owner.id !== user.id && <span className={styles.detail}>{`Belongs to ${owner.name}`}</span>}
          </>
        );
      },
    },
    {
      header: "State",
      cell: (alert) => (
        <>
          <StateBadge state={alert.state} />
          <span className={styles.detail}>{describeState(alert)}</span>
          {alert.paused !== null && (
            <span className={cx(styles.detail, styles.phoneOnly)}>{`Paused. ${alert.paused.reason}`}</span>
          )}
        </>
      ),
    },
    ...(isWhole && isAdministrator ? [ownerColumn<Alert>()] : []),
    nextColumn("Next check"),
    { header: "Actions", headerHidden: true, cell: (alert) => menu(alert, own(alert)) },
  ];

  return (
    <>
      <ListTable label="Alerts" items={alerts} keyOf={({ id }) => id} columns={columns} />
      <Dialog
        open={history !== undefined}
        wide
        title={`History of ${history?.name ?? ""}`}
        onClose={() => {
          setHistory(undefined);
        }}
      >
        {history !== undefined && <History alert={history} />}
      </Dialog>
      {dialogs}
    </>
  );
}

/** The condition can have been another one at the time of a check, so its value stands alone. */
function History({ alert: { id } }: { alert: Alert }) {
  return (
    <PagedView<Page & { checks: readonly CheckWithMessages[] }, CheckWithMessages>
      path={`/api/alerts/${id}/checks`}
      itemsOf={({ checks }) => checks}
      loading="Loading the history"
      failed="The history could not be loaded"
      more="Show older ones"
    >
      {(checks) =>
        checks.length === 0 ? (
          <EmptyState title="Not checked yet">Each check appears here. Old ones are deleted after a while.</EmptyState>
        ) : (
          <ListTable
            label="Checks"
            items={checks}
            keyOf={({ id: check }) => check}
            columns={[
              { header: "Checked", cell: ({ checked_at: at }) => describeTime(at) },
              {
                header: "Result",
                cell: ({ state, problem, ...read }) => (
                  <>
                    <StateBadge state={state} />
                    <span className={styles.detail}>
                      {[describeRead(read), problem ?? ""].filter((part) => part !== "").join(". ")}
                    </span>
                  </>
                ),
              },
              {
                header: "Messages",
                cell: (check) =>
                  describeMessages(check).map((text) => (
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

/** The button for a new alert, or why there cannot be one. */
export const NewAlert = ({ refusal, onNew }: { refusal: string | null; onNew: () => void }) =>
  refusal === null ? (
    <div>
      <Button icon="plus" onClick={onNew}>
        New alert
      </Button>
    </div>
  ) : (
    <p>{refusal}</p>
  );
