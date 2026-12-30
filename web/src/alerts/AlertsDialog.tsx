import { useState } from "react";

import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { useUnsavedChanges } from "../app/useUnsavedChanges";
import { useChannels } from "../recipients/recipients";
import type { ResultSet } from "../results/resultSet";
import type { Axis } from "../results/timeline";
import { Dialog, LoadingState } from "../ui";
import { AlertForm } from "./AlertForm";
import { AlertList, NewAlert } from "./AlertList";
import type { Alert, QuestionAlerts } from "./types";

export const alertsPath = (questionId: string) => `/api/questions/${questionId}/alerts`;

interface AlertsDialogProps {
  open: boolean;
  questionId: string;
  /** What the question is called, which a new alert can be named after. */
  questionName?: string | undefined;
  /** Opens the form for a new alert, and closes with it. */
  isNew?: boolean;
  /** Opens the form of this alert, and closes with it. Without one, the dialog lists those of the question. */
  alert?: Alert | undefined;
  /** The last result, whose columns are there to choose from. */
  result?: ResultSet | undefined;
  /** What the question draws. */
  axis?: Axis | undefined;
  /** Whether the page has changes of the question that are not saved. */
  isQuestionChanged?: boolean;
  onClose: () => void;
  onSaved?: () => void;
}

/** The alerts on a question, and the form for one. */
export const AlertsDialog = ({ open, ...props }: AlertsDialogProps) => open && <OpenDialog {...props} />;

function OpenDialog({ onClose, ...props }: Omit<AlertsDialogProps, "open">) {
  const [changed, setChanged] = useState(false);
  const { ask, dialog } = useUnsavedChanges(changed);
  return (
    <Dialog
      open
      wide
      title={props.isNew === true ? "New alert" : props.alert === undefined ? "Alerts" : "Edit alert"}
      loses={false}
      onClose={() => {
        ask(onClose);
      }}
    >
      <Content {...props} onClose={onClose} onChanged={setChanged} ask={ask} />
      {dialog}
    </Dialog>
  );
}

interface ContentProps extends Omit<AlertsDialogProps, "open"> {
  onChanged: (changed: boolean) => void;
  /** Does something that gives up what was entered, once the person agrees. */
  ask: (action: () => void) => void;
}

function Content({
  questionId,
  questionName,
  isNew = false,
  alert,
  result,
  axis,
  isQuestionChanged = false,
  onClose,
  onSaved,
  onChanged,
  ask,
}: ContentProps) {
  const alerts = useResource<QuestionAlerts>(alertsPath(questionId));
  const { channels, loading } = useChannels();
  const [editing, setEditing] = useState<Alert | "new" | undefined>(isNew ? "new" : alert);
  const leave = () => {
    if (alert === undefined && !isNew) {
      setEditing(undefined);
    } else {
      onClose();
    }
  };
  return (
    <ResourceView resource={alerts} loading="Loading the alerts" failed="The alerts could not be loaded">
      {(data) =>
        editing === "new" && data.refusal !== null ? (
          <p>{data.refusal}</p>
        ) : editing !== undefined ? (
          loading ? (
            <LoadingState>Loading the channels</LoadingState>
          ) : (
            <AlertForm
              questionId={questionId}
              questionName={questionName}
              alert={editing === "new" ? undefined : editing}
              settings={data}
              channels={channels}
              result={result}
              axis={axis}
              isQuestionChanged={isQuestionChanged}
              onChanged={onChanged}
              onCancel={() => {
                ask(leave);
              }}
              onSaved={() => {
                alerts.reload();
                onSaved?.();
                leave();
              }}
            />
          )
        ) : (
          <>
            {data.alerts.length === 0 ? (
              <p>An alert runs this question regularly, and tells people when its result needs attention.</p>
            ) : (
              <AlertList alerts={data.alerts} onEdit={setEditing} onChanged={alerts.reload} />
            )}
            <NewAlert
              refusal={data.refusal}
              onNew={() => {
                setEditing("new");
              }}
            />
          </>
        )
      }
    </ResourceView>
  );
}
