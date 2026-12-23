import { useState } from "react";

import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { Dialog, LoadingState } from "../ui";
import { AlertForm } from "./AlertForm";
import { AlertList, NewAlert } from "./AlertList";
import type { Alert, QuestionAlerts, SlackChannels } from "./types";

export const alertsPath = (questionId: string) => `/api/questions/${questionId}/alerts`;

interface AlertsDialogProps {
  open: boolean;
  questionId: string;
  /** Opens the form of this alert, and closes with it. Without one, the dialog lists those of the question. */
  alert?: Alert | undefined;
  onClose: () => void;
  onSaved?: () => void;
}

/** The alerts on a question, and the form for one. */
export function AlertsDialog({ open, onClose, ...props }: AlertsDialogProps) {
  return (
    <Dialog open={open} wide title={props.alert === undefined ? "Alerts" : "Edit alert"} onClose={onClose}>
      {open && <Content {...props} onClose={onClose} />}
    </Dialog>
  );
}

function Content({ questionId, alert, onClose, onSaved }: Omit<AlertsDialogProps, "open">) {
  const alerts = useResource<QuestionAlerts>(alertsPath(questionId));
  const slack = useResource<SlackChannels>("/api/slack/channels");
  const [editing, setEditing] = useState<Alert | "new" | undefined>(alert);
  const leave = () => {
    if (alert === undefined) {
      setEditing(undefined);
    } else {
      onClose();
    }
  };
  return (
    <ResourceView resource={alerts} loading="Loading the alerts" failed="The alerts could not be loaded">
      {(data) => editing !== undefined ? slack.loading ? <LoadingState>Loading the channels</LoadingState> : (
        <AlertForm
          questionId={questionId}
          alert={editing === "new" ? undefined : editing}
          settings={data}
          slack={slack.data ?? { channels: [], default: null }}
          onCancel={leave}
          onSaved={() => {
            alerts.reload();
            onSaved?.();
            leave();
          }}
        />
      ) : (
        <>
          {data.alerts.length === 0
            ? <p>An alert runs this question regularly, and tells people when its answer needs attention.</p>
            : <AlertList alerts={data.alerts} onEdit={setEditing} onChanged={alerts.reload} />}
          <NewAlert refusal={data.refusal} onNew={() => { setEditing("new"); }} />
        </>
      )}
    </ResourceView>
  );
}
