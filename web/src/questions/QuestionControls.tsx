import { type ReactNode, useState } from "react";

import { AlertsDialog } from "../alerts/AlertsDialog";
import { AlertStrip } from "../alerts/AlertStrip";
import type { Question, QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";
import { ArchiveNote } from "../app/ArchiveNote";
import { DeleteDialog } from "../app/DeleteDialog";
import { personalFolder } from "../app/folders";
import { FilingItems, useItemActions } from "../library/ItemActions";
import { usePageNavigate } from "../app/late";
import { Dependents } from "../app/Dependents";
import { useUndoDelete } from "../app/restoring";
import { AddToDashboard } from "../dashboards/AddToDashboard";
import { FromFiles } from "../files/FromFiles";
import { PrintItem } from "../print/PrintItem";
import type { ResultSet } from "../results/resultSet";
import type { StoredInfo } from "../runs/run";
import { ScheduleDialog } from "../schedules/ScheduleDialog";
import { ScheduleStrip } from "../schedules/ScheduleStrip";
import { Button, Icon, IconButton, Menu, MenuItem, useWide } from "../ui";
import { questionVersions } from "../versions/kinds";
import type { QuestionContent } from "../versions/types";
import { VersionsDialog } from "../versions/VersionsDialog";
import type { ResultView } from "../workspace/QuestionWorkspace";
import { ConflictDialog } from "./ConflictDialog";
import type { Draft } from "./draft";
import { QuestionDialog } from "./QuestionDialog";
import styles from "./QuestionControls.module.css";
import type { QuestionDraft } from "./useQuestionDraft";
import { type NamedChartSpec, toAxis } from "./visualization";

/** Which database is asked. */
export function QuestionSubtitle<D extends Draft>({
  editing,
  onChange,
}: {
  editing: QuestionDraft<D>;
  onChange: (id: string) => void;
}) {
  const { connection, connections } = editing;
  return (
    <span className={styles.subtitle}>
      <select
        aria-label="Connection"
        className={styles.connection}
        value={connection?.id ?? ""}
        aria-invalid={connection === undefined}
        onChange={(event) => {
          onChange(event.target.value);
        }}
      >
        {connection === undefined && (
          <option value="" disabled>
            Choose a connection
          </option>
        )}
        {connections.map(({ id, name }) => (
          <option key={id} value={id}>
            {name}
          </option>
        ))}
      </select>
      <Icon name="chevron-down" size={12} />
    </span>
  );
}

/** What stands above the answer about the files that it comes from, its schedule, its alerts and the dashboards that a change concerns, or undefined without any. */
export function noticeOf<D extends Draft>(
  { saved, managed, schedule, alerts, usedOn, readBy, setDialog }: QuestionDraft<D>,
  stored: StoredInfo | undefined,
): ReactNode {
  const isScheduled = saved?.scheduled === true;
  return managed !== undefined || isScheduled || alerts.length > 0 || usedOn.length > 0 || readBy.length > 0 ? (
    <>
      {managed !== undefined && <FromFiles kind="question" place={managed} />}
      {usedOn.length > 0 && (
        <p role="status" className={styles.used}>
          {`${usedOn.length === 1 ? "1 dashboard shows" : `${String(usedOn.length)} dashboards show`} this question, and what you change once you save it: ${usedOn
            .slice(0, 3)
            .map(({ name }) => name)
            .join(", ")}${usedOn.length > 3 ? " and others" : ""}.`}
        </p>
      )}
      {readBy.length > 0 && (
        <p role="status" className={styles.used}>
          {`${readBy.length === 1 ? "1 question reads" : `${String(readBy.length)} questions read`} the result of this one, by the names of its columns: ${readBy
            .slice(0, 3)
            .map(({ name }) => name)
            .join(", ")}${readBy.length > 3 ? " and others" : ""}.`}
        </p>
      )}
      {isScheduled && (
        <ScheduleStrip
          schedule={schedule}
          stored={stored}
          onChange={() => {
            setDialog("schedule");
          }}
        />
      )}
      {alerts.length > 0 && (
        <AlertStrip
          alerts={alerts}
          onOpen={() => {
            setDialog("alerts");
          }}
        />
      )}
    </>
  ) : undefined;
}

/** Which dashboards a restored version changes too. The server says the rest. */
function UsedOn({ questionId }: { questionId: string }) {
  const { data } = useResource<QuestionUsage>(`/api/questions/${questionId}/usage`);
  const count = data?.dashboards.length ?? 0;
  return count === 0 ? null : (
    <p>
      {count === 1
        ? "1 dashboard shows this question, so it changes too."
        : `${String(count)} dashboards show this question, so they change too.`}
    </p>
  );
}

/** What is done rarely with a question as a whole. */
export function QuestionMenu<D extends Draft>({
  editing,
  onStartAgain,
  children,
}: {
  editing: QuestionDraft<D>;
  /** Called when a new question was given up, to forget what belonged to it. */
  onStartAgain: () => void;
  children?: ReactNode;
}) {
  const { saved, changed, onConnection, setDialog, discard } = editing;
  const navigate = usePageNavigate();
  const { act, dialogs } = useItemActions(editing.refile);
  const wide = useWide();
  const [adding, setAdding] = useState(false);
  return (
    <>
      {saved !== undefined && wide && (
        <Button
          icon="dashboards"
          onClick={() => {
            setAdding(true);
          }}
        >
          Add to dashboard
        </Button>
      )}
      {saved !== undefined && wide && (
        <IconButton
          icon="bell"
          label="Alerts"
          onClick={() => {
            setDialog("alerts");
          }}
        />
      )}
      <Menu label="Question" trigger={(props) => <IconButton {...props} icon="more" label="More for this question" />}>
        {saved !== undefined && (
          <MenuItem
            onSelect={() => {
              onConnection(() => {
                setDialog("save");
              });
            }}
          >
            Name and description
          </MenuItem>
        )}
        {saved !== undefined && (
          <MenuItem
            onSelect={() => {
              onConnection(() => {
                setDialog("copy");
              });
            }}
          >
            Save as a new question
          </MenuItem>
        )}
        {saved !== undefined && (
          <FilingItems
            item={{ kind: "question", id: saved.id, name: saved.name, owner: saved.owner, folder_id: saved.folder_id }}
            canChange
            onAct={act}
          />
        )}
        {saved !== undefined && !wide && (
          <MenuItem
            onSelect={() => {
              setAdding(true);
            }}
          >
            Add to dashboard
          </MenuItem>
        )}
        {saved !== undefined && (
          <MenuItem
            onSelect={() => {
              setDialog("schedule");
            }}
          >
            Schedule
          </MenuItem>
        )}
        {saved !== undefined && (
          <MenuItem
            onSelect={() => {
              setDialog("alerts");
            }}
          >
            Alerts
          </MenuItem>
        )}
        {saved !== undefined && (
          <MenuItem
            onSelect={() => {
              setDialog("versions");
            }}
          >
            Version history
          </MenuItem>
        )}
        <PrintItem />
        {children}
        {changed &&
          (saved === undefined ? (
            <MenuItem
              onSelect={() => {
                discard();
                onStartAgain();
              }}
            >
              Start again
            </MenuItem>
          ) : (
            <MenuItem onSelect={discard}>Discard changes</MenuItem>
          ))}
        <MenuItem
          onSelect={() => {
            void navigate("/questions");
          }}
        >
          All questions
        </MenuItem>
        {saved !== undefined && (
          <MenuItem
            danger
            onSelect={() => {
              setDialog("delete");
            }}
          >
            Delete
          </MenuItem>
        )}
      </Menu>
      {dialogs}
      {saved !== undefined && (
        <AddToDashboard
          open={adding}
          question={saved}
          isChanged={changed}
          onClose={() => {
            setAdding(false);
          }}
          onMoved={editing.refile}
        />
      )}
    </>
  );
}

interface QuestionDialogsProps<D extends Draft> {
  editing: QuestionDraft<D>;
  /** What the person looks at. */
  view: ResultView;
  /** The chart for the last result, until someone chooses one. */
  suggestion: NamedChartSpec | undefined;
  /** The last result, if there is one. */
  result: ResultSet | undefined;
  /** Called with a newer version of someone else, to show it. */
  onLoad: (newest: Question) => void;
  /** Called when it got its first schedule, so that there is a result without waiting for the first run. */
  onScheduled: (question: Question) => void;
}

/** Saving, conflicts with other people and deleting. */
export function QuestionDialogs<D extends Draft>({
  editing,
  view,
  suggestion,
  result,
  onLoad,
  onScheduled,
}: QuestionDialogsProps<D>) {
  const { saved, draft, dialog, setDialog, conflict, setConflict, saving, write, saveOver } = editing;
  const undo = useUndoDelete();
  const close = () => {
    setDialog(undefined);
  };
  return (
    <>
      <QuestionDialog
        open={dialog === "save" || dialog === "copy"}
        title={saved === undefined || dialog === "copy" ? "Save as a new question" : "Name and description"}
        draft={dialog === "copy" ? { ...draft, name: `${draft.name} (copy)` } : draft}
        // What was private, or can have been, is not shared by accident.
        folderId={editing.mayBePrivate ? personalFolder : undefined}
        isNew={saved === undefined || dialog === "copy"}
        shownAs={saved === undefined && view === "chart" && suggestion !== undefined ? "chart" : draft.showAs}
        chart={draft.chart ?? suggestion}
        saving={saving}
        onClose={close}
        onSave={async (next) => {
          const id = dialog === "copy" ? undefined : saved?.id;
          if (id === undefined) {
            await write({ ...next, version: undefined }, undefined);
            return true;
          }
          return saveOver(next, id);
        }}
      />
      <ConflictDialog
        questionId={saved?.id}
        mine={conflict}
        onClose={() => {
          setConflict(undefined);
        }}
        onLoad={onLoad}
        onOverwrite={(next) => write(next, saved?.id)}
        onSaveCopy={(next, folderId) =>
          write({ ...next, folderId, name: `${next.name} (copy)`, version: undefined }, undefined)
        }
      />
      {saved !== undefined && (
        <ScheduleDialog
          open={dialog === "schedule"}
          questionId={saved.id}
          onClose={close}
          onChanged={(schedule) => {
            editing.changeSchedule(schedule);
            if (saved.scheduled !== true && schedule.schedule !== null) {
              onScheduled({ ...saved, scheduled: true });
            }
          }}
        />
      )}
      {saved !== undefined && (
        <AlertsDialog
          open={dialog === "alerts"}
          questionId={saved.id}
          questionName={saved.name}
          // Those of unsaved work may not exist in what the alert asks.
          result={editing.changed ? undefined : result}
          axis={toAxis(saved.visualization)}
          isQuestionChanged={editing.changed}
          onClose={() => {
            close();
            editing.reloadAlerts();
          }}
        />
      )}
      {saved !== undefined && (
        <VersionsDialog<QuestionContent, Question>
          open={dialog === "versions"}
          path={`/api/questions/${saved.id}`}
          name={saved.name}
          kind={questionVersions}
          blocked={editing.changed ? "Save or discard your changes before you restore a version." : undefined}
          warning={<UsedOn questionId={saved.id} />}
          onClose={close}
          onRestored={(restored) => {
            editing.reloadLists();
            onLoad(restored);
          }}
        />
      )}
      <DeleteDialog
        kind="question"
        done="is in the archive now."
        item={
          dialog === "delete" && saved !== undefined
            ? { path: `/api/questions/${saved.id}`, name: saved.name }
            : undefined
        }
        onClose={close}
        onDeleted={editing.leaveDeleted}
        onUndo={() => {
          if (saved !== undefined) {
            undo([{ kind: "question", id: saved.id, name: saved.name }]);
          }
        }}
      >
        <ArchiveNote questions={1} dashboards={0} />
        {dialog === "delete" && saved !== undefined && (
          <Dependents items={[{ kind: "question", id: saved.id, name: saved.name }]} />
        )}
      </DeleteDialog>
    </>
  );
}
