import { useState } from "react";
import { Link } from "react-router";

import { type Page, PagedView } from "../app/PagedView";
import styles from "../schedules/owned.module.css";
import { nextColumn, ownerColumn } from "../schedules/ownedColumns";
import { useOwnedActions } from "../schedules/useOwnedActions";
import { describeSchedule, describeTime } from "../schedules/words";
import { useSession } from "../session/session";
import { Button, cx, Dialog, EmptyState, type ListColumn, ListTable, MenuItem } from "../ui";
import { StateBadge } from "./StateBadge";
import type { Alert, CheckWithMessages } from "./types";
import { describeCondition, describeMessages, describeState } from "./words";

const mutes = [{ hours: 1, label: "Mute for an hour" }, { hours: 24, label: "Mute for a day" }, { hours: 168, label: "Mute for a week" }];

interface AlertListProps {
  alerts: readonly Alert[];
  /** Whether each one says on which question it is, and has a column for whose it is. */
  isWhole?: boolean;
  onEdit: (alert: Alert) => void;
  onChanged: () => void;
}

/** Alerts with their states and what can be done with each. */
export function AlertList({ alerts, isWhole = false, onEdit, onChanged }: AlertListProps) {
  const { user } = useSession();
  const [history, setHistory] = useState<Alert>();
  const isAdministrator = user.role === "administrator";
  const { change, menu, dialogs, pathOf } = useOwnedActions<Alert>({
    kind: "alert", again: "is checked again.", lost: <p>Its history is deleted too, and nobody is told any more. This cannot be undone.</p>, onChanged,
  });

  const own = (alert: Alert) => (isOwner: boolean) => {
    const mute = `${pathOf(alert)}/mute`;
    return (
      <>
        {isOwner && alert.question !== null && <MenuItem onSelect={() => { onEdit(alert); }}>Edit</MenuItem>}
        <MenuItem onSelect={() => { setHistory(alert); }}>History</MenuItem>
        {isOwner && (alert.muted_until === null
          ? mutes.map(({ hours, label }) => (
            <MenuItem key={hours} onSelect={() => { void change(alert, mute, "is muted.", { until: new Date(Date.now() + hours * 3_600_000).toISOString() }); }}>{label}</MenuItem>
          ))
          : <MenuItem onSelect={() => { void change(alert, mute, "sends messages again.", { until: null }); }}>Unmute</MenuItem>)}
      </>
    );
  };

  const columns: ListColumn<Alert>[] = [
    {
      header: "Name",
      cell: ({ name, condition, schedule, question, owner, paused }) => (
        <>
          {isWhole && question !== null ? <Link to={`/questions/${question.id}`}>{name}</Link> : name}
          {isWhole && <span className={styles.detail}>{question === null ? (paused?.by === "archive" ? "Its question is in the archive" : "You have no access to its question any more") : `On ${question.name}`}</span>}
          <span className={styles.detail}>{describeCondition(condition)}</span>
          <span className={styles.detail}>{describeSchedule(schedule)}</span>
          {isWhole && isAdministrator && <span className={cx(styles.detail, styles.phoneOnly)}>{owner.name}</span>}
          {!isWhole && owner.id !== user.id && <span className={styles.detail}>{`Belongs to ${owner.name}`}</span>}
        </>
      ),
    },
    { header: "State", cell: (alert) => (
      <>
        <StateBadge state={alert.state} />
        <span className={styles.detail}>{describeState(alert)}</span>
        {alert.paused !== null && <span className={cx(styles.detail, styles.phoneOnly)}>{`Paused. ${alert.paused.reason}`}</span>}
      </>
    ) },
    ...(isWhole && isAdministrator ? [ownerColumn<Alert>()] : []),
    nextColumn("Next check"),
    { header: "Actions", headerHidden: true, cell: (alert) => menu(alert, own(alert)) },
  ];

  return (
    <>
      <ListTable label="Alerts" items={alerts} keyOf={({ id }) => id} columns={columns} />
      <Dialog open={history !== undefined} wide title={`History of ${history?.name ?? ""}`} onClose={() => { setHistory(undefined); }}>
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
      {(checks) => checks.length === 0 ? (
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
              cell: ({ state, value, problem }) => (
                <><StateBadge state={state} /><span className={styles.detail}>{[value ?? "", problem ?? ""].filter((part) => part !== "").join(". ")}</span></>
              ),
            },
            { header: "Messages", cell: (check) => describeMessages(check).map((text) => <span key={text} className={styles.detail}>{text}</span>) },
          ]}
        />
      )}
    </PagedView>
  );
}

/** The button for a new alert, or why there cannot be one. */
export const NewAlert = ({ refusal, onNew }: { refusal: string | null; onNew: () => void }) =>
  refusal === null ? <div><Button icon="plus" onClick={onNew}>New alert</Button></div> : <p>{refusal}</p>;
