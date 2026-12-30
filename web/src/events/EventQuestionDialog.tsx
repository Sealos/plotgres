import { useEffect, useState } from "react";

import { isAborted } from "../api/errors";
import { toFormErrors } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import type { Question } from "../api/types";
import { FolderField } from "../app/FolderField";
import { useFolders } from "../app/library";
import { ResourceView } from "../app/ResourceView";
import { headingOf, isTemporal, type ResultColumn } from "../results/resultSet";
import { type Outcome, run, savedRun } from "../runs/run";
import { useSession } from "../session/session";
import {
  Button,
  Dialog,
  EmptyState,
  ErrorState,
  Form,
  type FormErrors,
  FormFields,
  LoadingState,
  Select,
  textOf,
  useToast,
} from "../ui";
import { eventQuestionsPath, type EventQuestion } from "./types";

interface EventQuestionDialogProps {
  /** The question that gets events, or one that has them already. */
  about: Named | EventQuestion | undefined;
  onClose: () => void;
  onSaved: () => void;
}

const isSaved = (about: Named | EventQuestion): about is EventQuestion => "question" in about;

/** Says which columns of a question are the time and the name of events. */
export function EventQuestionDialog({ about, onClose, onSaved }: EventQuestionDialogProps) {
  const question = about === undefined || !isSaved(about) ? about : about.question;
  return (
    <Dialog open={about !== undefined} title={`Events from ${question?.name ?? ""}`} onClose={onClose}>
      {about !== undefined && question !== undefined && (
        <Loaded
          key={question.id}
          questionId={question.id}
          saved={isSaved(about) ? about : undefined}
          onClose={onClose}
          onSaved={onSaved}
        />
      )}
    </Dialog>
  );
}

function Loaded({
  questionId,
  ...props
}: {
  questionId: string;
  saved: EventQuestion | undefined;
  onClose: () => void;
  onSaved: () => void;
}) {
  const question = useResource<Question>(`/api/questions/${questionId}`);
  return (
    <ResourceView resource={question} loading="Loading the question" failed="The question could not be loaded">
      {(data) => <Columns question={data} {...props} />}
    </ResourceView>
  );
}

/** Only a result says which columns a question has. */
function Columns({
  question,
  ...props
}: {
  question: Question;
  saved: EventQuestion | undefined;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { api } = useSession();
  const [outcome, setOutcome] = useState<Outcome>();
  useEffect(() => {
    const controller = new AbortController();
    run(api, savedRun(question, {}, { stored: true }), controller.signal).then(
      (answer) => {
        if (!controller.signal.aborted) {
          setOutcome(answer);
        }
      },
      (error: unknown) => {
        if (!isAborted(error, controller.signal)) {
          throw error;
        }
      },
    );
    return () => {
      controller.abort();
    };
  }, [api, question]);
  if (outcome === undefined) {
    return <LoadingState>Asking the question for its columns</LoadingState>;
  }
  if (outcome.state !== "succeeded") {
    return (
      <ErrorState title="The question has no result">
        {outcome.state === "failed" ? outcome.error.message : "It was cancelled."}
      </ErrorState>
    );
  }
  const { columns } = outcome.result;
  const times = columns.filter(({ type }) => isTemporal(type));
  if (times.length === 0 || columns.length < 2) {
    return (
      <EmptyState title="No valid event rows found">
        The question needs a column with a date or a time, and another one with a name.
      </EmptyState>
    );
  }
  return <EventQuestionForm question={question} columns={columns} times={times} {...props} />;
}

function EventQuestionForm({
  question,
  columns,
  times,
  saved,
  onClose,
  onSaved,
}: {
  question: Question;
  columns: readonly ResultColumn[];
  times: readonly ResultColumn[];
  saved: EventQuestion | undefined;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const places = useFolders();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const optionsOf = (some: readonly ResultColumn[]) =>
    some.map((column) => ({ value: column.name, label: headingOf(column) }));
  const names = columns.filter(({ type }) => !isTemporal(type));
  const known = (name: string | undefined, some: readonly ResultColumn[]) =>
    some.find((column) => column.name === name)?.name;

  async function save(values: FormData) {
    setPending(true);
    try {
      await api.request(saved === undefined ? eventQuestionsPath : `${eventQuestionsPath}/${saved.id}`, {
        method: saved === undefined ? "POST" : "PUT",
        body: {
          question_id: question.id,
          time_column: textOf(values, "time"),
          name_column: textOf(values, "name"),
          folder_id: textOf(values, "folder"),
        },
      });
      toast("success", `Charts show the rows of ${question.name} as events.`);
      onSaved();
      onClose();
    } catch (error) {
      setErrors(toFormErrors(error, { unknown_folder: "folder", private_question: "folder", not_owner: "folder" }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <p>
        Each row is an event. The question runs with the access of the person who looks at a chart, so only people who
        can see the question see its events. Plotgres uses the first 500 rows.
      </p>
      <FormFields saving={pending}>
        <Select
          name="time"
          label="When"
          defaultValue={known(saved?.time_column, times) ?? times[0]?.name}
          options={optionsOf(times)}
        />
        <Select
          name="name"
          label="Name"
          defaultValue={
            known(saved?.name_column, columns) ??
            (names.find(({ type }) => type === "text" || type.startsWith("character")) ?? names[0] ?? columns[0])?.name
          }
          options={optionsOf(columns)}
        />
        <FolderField
          places={places}
          defaultValue={saved?.folder_id ?? question.folder_id}
          hint="Charts show the events if their question or dashboard is in the same folder, or in one inside. Those in the first folder are on every chart."
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={!places.isLoaded}>
          Save
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
