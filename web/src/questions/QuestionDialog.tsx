import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { useLatest } from "../app/late";
import { Button, Dialog, Form, type FormErrors, FormFields, requireFields, Select, TextArea, TextField, textOf } from "../ui";
import type { Draft } from "./draft";
import { type NamedChartSpec, visualizationNames } from "./visualization";

interface QuestionDialogProps {
  open: boolean;
  title: string;
  draft: Draft;
  /** What is chosen at first. */
  shownAs: Draft["showAs"];
  /** The chart that would be saved. Without one it can only be a table. */
  chart: NamedChartSpec | undefined;
  /** While another save runs. */
  saving: boolean;
  onClose: () => void;
  /** Rejects with what the server answered, which the form then shows. Resolves with whether the dialog is done. */
  onSave: (draft: Draft) => Promise<boolean>;
}

/** Asks for what the workspace does not show: the name, the description and how others see the answer. */
export function QuestionDialog({ open, title, onClose, ...props }: QuestionDialogProps) {
  return (
    <Dialog open={open} title={title} onClose={onClose}>
      <QuestionForm {...props} onClose={onClose} />
    </Dialog>
  );
}

function QuestionForm({ draft, shownAs, chart, saving, onSave, onClose }: Omit<QuestionDialogProps, "open" | "title">) {
  const [submitted, setSubmitted] = useState(false);
  const pending = submitted || saving;
  const [errors, setErrors] = useState<FormErrors>();
  const attempt = useLatest();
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
            setErrors(toFormErrors(error, { invalid_name: "name", invalid_description: "description" }));
          })
          .finally(() => { setSubmitted(false); });
      }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" defaultValue={draft.name} data-autofocus />
        <TextArea name="description" label="Description" optional rows={2} defaultValue={draft.description} />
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
              : "On dashboards, and first when somebody opens it."
          }
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>Save question</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}
