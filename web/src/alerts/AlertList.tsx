import { useState } from "react";
import { Link } from "react-router";

import { OwnerForm } from "../activity/Schedules";
import { describeError } from "../api/failures";
import { DeleteDialog } from "../app/DeleteDialog";
import { type Page, PagedView } from "../app/PagedView";
import { describeSchedule, describeTime } from "../schedules/words";
import { useSession } from "../session/session";
import { Badge, Button, cx, Dialog, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem, useToast } from "../ui";
import styles from "./alerts.module.css";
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
  const { api, user } = useSession();
  const toast = useToast();
  const [asked, setAsked] = useState<ReadonlySet<string>>(new Set());
  const [dialog, setDialog] = useState<{ kind: "history" | "delete" | "owner"; alert: Alert }>();
  const close = () => { setDialog(undefined); };
  const isAdministrator = user.role === "administrator";

  const change = async ({ id, name }: Alert, path: string, done: string, body?: object) => {
    setAsked((ids) => new Set(ids).add(id));
    try {
      await api.request(path, { method: "POST", ...(body === undefined ? {} : { body }) });
      toast("success", `${name} ${done}`);
    } catch (error) {
      toast("error", `${name} was not changed. ${describeError(error)}`);
    }
    setAsked((ids) => new Set([...ids].filter((each) => each !== id)));
    onChanged();
  };

  const menu = (alert: Alert) => {
    const isOwner = alert.owner.id === user.id;
    const path = `/api/alerts/${alert.id}`;
    const pausePath = isAdministrator ? `/api/schedules/${alert.id}` : path;
    // What an administrator paused, only an administrator starts again.
    const mayStart = alert.paused?.by !== "archive" && (isAdministrator || alert.paused?.by !== "administrator");
    const mayTakeOver = isAdministrator && !isOwner && alert.paused?.by === "owner";
    return (
      <Menu label={`Actions for ${alert.name}`} trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${alert.name}`} pending={asked.has(alert.id)} />}>
        {isOwner && alert.question !== null && <MenuItem onSelect={() => { onEdit(alert); }}>Edit</MenuItem>}
        <MenuItem onSelect={() => { setDialog({ kind: "history", alert }); }}>History</MenuItem>
        {isOwner && (alert.muted_until === null
          ? mutes.map(({ hours, label }) => (
            <MenuItem key={hours} onSelect={() => { void change(alert, `${path}/mute`, "is muted.", { until: new Date(Date.now() + hours * 3_600_000).toISOString() }); }}>{label}</MenuItem>
          ))
          : <MenuItem onSelect={() => { void change(alert, `${path}/mute`, "sends messages again.", { until: null }); }}>Unmute</MenuItem>)}
        {alert.paused === null
          ? <MenuItem onSelect={() => { void change(alert, `${isOwner ? path : pausePath}/pause`, "is paused."); }}>Pause</MenuItem>
          : mayStart && <MenuItem onSelect={() => { void change(alert, `${pausePath}/resume`, "is checked again."); }}>Start again</MenuItem>}
        {mayTakeOver && <MenuItem onSelect={() => { void change(alert, `${pausePath}/pause`, "stays paused until an administrator starts it again."); }}>Keep the owner from starting it</MenuItem>}
        {isAdministrator && <MenuItem onSelect={() => { setDialog({ kind: "owner", alert }); }}>Give to someone else</MenuItem>}
        <MenuItem danger onSelect={() => { setDialog({ kind: "delete", alert }); }}>Delete</MenuItem>
      </Menu>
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
    ...(isWhole && isAdministrator ? [{
      header: "Owner",
      cell: ({ owner }: Alert) => <>{owner.name}{!owner.active && <> <Badge tone="warning">Deactivated</Badge></>}</>,
      wideOnly: true,
    }] : []),
    {
      header: "Next check",
      cell: ({ paused, owner, next_run_at: next }) =>
        paused !== null ? <><Badge tone="warning">Paused</Badge><span className={styles.detail}>{paused.reason}</span></> : owner.active ? describeTime(next) : "Stands still",
      wideOnly: true,
    },
    { header: "Actions", headerHidden: true, cell: menu },
  ];

  return (
    <>
      <ListTable label="Alerts" items={alerts} keyOf={({ id }) => id} columns={columns} />
      <Dialog open={dialog?.kind === "history"} wide title={`History of ${dialog?.alert.name ?? ""}`} onClose={close}>
        {dialog !== undefined && <History alert={dialog.alert} />}
      </Dialog>
      <Dialog open={dialog?.kind === "owner"} title="Give to someone else" onClose={close}>
        {dialog !== undefined && (
          <OwnerForm schedule={{ id: dialog.alert.id, title: dialog.alert.name, owner: dialog.alert.owner }} onClose={close} onDone={() => { close(); onChanged(); }} />
        )}
      </Dialog>
      <DeleteDialog
        kind="alert"
        item={dialog?.kind === "delete" ? { path: `/api/alerts/${dialog.alert.id}`, name: dialog.alert.name } : undefined}
        onClose={close}
        onDeleted={onChanged}
      >
        <p>Its history is deleted too, and nobody is told any more. This cannot be undone.</p>
      </DeleteDialog>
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
