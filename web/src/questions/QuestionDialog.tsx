import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { FolderField } from "../app/FolderField";
import { useLatest } from "../app/late";
import { useFolders, visualizationNames } from "../app/library";
import { TagsField, tagsOf } from "../app/TagsField";
import {
  Button,
  Dialog,
  Form,
  type FormErrors,
  FormFields,
  requireFields,
  Select,
  TextArea,
  TextField,
  textOf,
} from "../ui";
import type { Draft } from "./draft";
import type { NamedChartSpec } from "./visualization";

interface QuestionDialogProps<D extends Draft> {
  open: boolean;
  title: string;
  draft: D;
  /** Whether it becomes a new question, which needs a place. */
  isNew: boolean;
  /** Where a new one goes unless the person decides otherwise. Without it, where they saved last. */
  folderId?: string | undefined;
  /** What is chosen at first. */
  shownAs: D["showAs"];
  /** The chart that would be saved. Without one it can only be a table. */
  chart: NamedChartSpec | undefined;
  /** While another save runs. */
  saving: boolean;
  onClose: () => void;
  /** Rejects with what the server answered, which the form then shows. Resolves with whether the dialog is done. */
  onSave: (draft: D) => Promise<boolean>;
}

/** Asks for what the workspace does not show: the name, the description and how others see the answer. */
export function QuestionDialog<D extends Draft>({ open, title, onClose, ...props }: QuestionDialogProps<D>) {
  return (
    <Dialog open={open} title={title} onClose={onClose}>
      <QuestionForm {...props} onClose={onClose} />
    </Dialog>
  );
}

function QuestionForm<D extends Draft>({
  draft,
  isNew,
  folderId,
  shownAs,
  chart,
  saving,
  onSave,
  onClose,
}: Omit<QuestionDialogProps<D>, "open" | "title">) {
  const [submitted, setSubmitted] = useState(false);
  const pending = submitted || saving;
  const [errors, setErrors] = useState<FormErrors>();
  const attempt = useLatest();
  const places = useFolders();
  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Give the question a name, for example Orders per day." })}
      onSubmit={(values) => {
        const showAs = chart !== undefined && textOf(values, "showAs") === "chart" ? "chart" : "table";
        setSubmitted(true);
        const signal = attempt.begin();
        onSave({
          ...draft,
          name: textOf(values, "name").trim(),
          description: textOf(values, "description").trim(),
          tags: tagsOf(values),
          ...(isNew ? { folderId: textOf(values, "folder") } : {}),
          showAs,
          chart,
        })
          .then((done) => {
            // Another dialog can be open by now.
            if (done && !signal.aborted) {
              onClose();
            }
          })
          .catch((error: unknown) => {
            setErrors(
              toFormErrors(error, {
                invalid_name: "name",
                invalid_description: "description",
                unknown_folder: "folder",
                invalid_tags: "tags",
              }),
            );
          })
          .finally(() => {
            setSubmitted(false);
          });
      }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" defaultValue={draft.name} data-autofocus />
        <TextArea name="description" label="Description" optional rows={2} defaultValue={draft.description} />
        {isNew && <FolderField places={places} defaultValue={folderId} />}
        <TagsField defaultValue={draft.tags} />
        <Select
          name="showAs"
          label="Show it as"
          defaultValue={chart === undefined ? "table" : shownAs}
          options={[
            { value: "table", label: "Table" },
            ...(chart === undefined ? [] : [{ value: "chart", label: visualizationNames[chart.type] }]),
          ]}
          hint={
            chart === undefined
              ? "Run a query with numbers to be able to choose a chart."
              : "On dashboards, and when someone opens the question."
          }
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending} disabled={isNew && !places.isLoaded}>
          Save question
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
