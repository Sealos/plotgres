import { useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { QuestionSchedule } from "../api/types";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, FormFields, useToast } from "../ui";
import { describeLastRun } from "./ScheduleStrip";
import styles from "./schedules.module.css";
import { TimingFields, TimingWords } from "./TimingFields";
import { timingRefusals, useTiming } from "./timing";
import { describeNextRun } from "./words";

export const schedulePath = (questionId: string) => `/api/questions/${questionId}/schedule`;

interface ScheduleDialogProps {
  open: boolean;
  questionId: string;
  onClose: () => void;
  /** With the schedule as it is now. Its `schedule` is null if it was removed. */
  onChanged: (schedule: QuestionSchedule) => void;
}

/** When a question runs. Without a schedule, its results are not stored. */
export function ScheduleDialog({ open, onClose, ...props }: ScheduleDialogProps) {
  return (
    <Dialog open={open} title="Schedule" onClose={onClose}>
      {open && <Loaded {...props} onClose={onClose} />}
    </Dialog>
  );
}

function Loaded({ questionId, ...props }: Omit<ScheduleDialogProps, "open">) {
  const schedule = useResource<QuestionSchedule>(schedulePath(questionId));
  return (
    <ResourceView resource={schedule} loading="Loading the schedule" failed="The schedule could not be loaded">
      {(data) => <ScheduleForm {...props} questionId={questionId} current={data} />}
    </ResourceView>
  );
}

function ScheduleForm({
  questionId,
  current,
  onClose,
  onChanged,
}: Omit<ScheduleDialogProps, "open"> & { current: QuestionSchedule }) {
  const { api, user } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const { schedule: saved, owner, refusal } = current;
  const timing = useTiming(saved);
  const [pending, setPending] = useState<"save" | "remove">();
  const [errors, setErrors] = useState<FormErrors>();

  async function send(action: "save" | "remove") {
    const signal = requests.begin();
    setPending(action);
    try {
      const next =
        action === "save"
          ? await api.request<QuestionSchedule>(schedulePath(questionId), { method: "PUT", body: timing.times })
          : await api
              .request(schedulePath(questionId), { method: "DELETE" })
              .then((): QuestionSchedule => ({ ...current, schedule: null, result: null }));
      toast(
        "success",
        action === "save" ? "The schedule was saved." : "The schedule and its stored result were removed.",
      );
      onChanged(next);
      if (!signal.aborted) {
        onClose();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The schedule was not changed. ${describeError(error)}`);
      } else {
        setErrors(toFormErrors(error, timingRefusals));
      }
    }
    setPending(undefined);
  }

  const remove = saved !== null && (
    <Button
      variant="quiet"
      pending={pending === "remove"}
      onClick={() => {
        void send("remove");
      }}
    >
      Remove schedule
    </Button>
  );
  if (refusal !== null) {
    return (
      <>
        <p>{refusal}</p>
        <div>
          {remove} <Button onClick={onClose}>Close</Button>
        </div>
      </>
    );
  }
  return (
    <Form
      pending={pending !== undefined}
      errors={errors}
      validate={timing.problems}
      onSubmit={() => {
        void send("save");
      }}
    >
      <p>
        The question runs with your access, and its result is stored, encrypted. Everyone who can open the question sees
        it at once, also on dashboards. Only the default values of its parameters are used.
      </p>
      {saved !== null && <ScheduleFacts schedule={current} />}
      <FormFields saving={pending !== undefined}>
        <TimingFields timing={timing} autoFocus />
      </FormFields>
      <TimingWords timing={timing} />
      {owner !== null && owner.id !== user.id && (
        <p>{`${owner.name} owns this schedule. If you save it, it runs with your access and belongs to you.`}</p>
      )}
      <div>
        <Button type="submit" variant="primary" pending={pending === "save"}>
          Save schedule
        </Button>{" "}
        {remove}{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

function ScheduleFacts({
  schedule: { schedule, owner, next_run_at, paused, last_run },
}: {
  schedule: QuestionSchedule;
}) {
  return (
    <ul className={styles.facts}>
      {owner !== null && (
        <li>{`Runs with the access of ${owner.name}${owner.active ? "" : ", who was deactivated, so it is paused"}`}</li>
      )}
      {paused !== null ? (
        <li>{`Paused. ${paused.reason}`}</li>
      ) : (
        schedule !== null && next_run_at !== null && <li>{describeNextRun(next_run_at, schedule)}</li>
      )}
      {last_run !== null && (
        <li>
          {describeLastRun(last_run)}
          {last_run.error !== null && `: ${last_run.error}`}
        </li>
      )}
    </ul>
  );
}
