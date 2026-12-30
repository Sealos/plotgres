import { useState } from "react";
import { useNavigate } from "react-router";

import { describeError, toFormErrors } from "../api/failures";
import { useLatest } from "../app/late";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, FormFields, requireFields, textOf, TextField, useToast } from "../ui";
import { pageOf, type PeopleGroup, peopleGroupsPath } from "./groups";

interface NameDialogProps {
  open: boolean;
  /** Undefined for a new one, whose page then opens. */
  group?: PeopleGroup;
  onClose: () => void;
  onRenamed?: () => void;
  /** After a new one was made whose page does not open, because the dialog was closed meanwhile. */
  onMade?: () => void;
}

/** Makes a group, or gives it another name. */
export function NameDialog({ open, ...props }: NameDialogProps) {
  return (
    <Dialog
      open={open}
      title={props.group === undefined ? "Create a group" : `Rename “${props.group.name}”`}
      onClose={props.onClose}
    >
      <NameForm {...props} />
    </Dialog>
  );
}

function NameForm({ group, onClose, onRenamed, onMade }: Omit<NameDialogProps, "open">) {
  const { api } = useSession();
  const toast = useToast();
  const navigate = useNavigate();
  const attempt = useLatest();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function save(values: FormData) {
    const name = textOf(values, "name").trim();
    const signal = attempt.begin();
    setPending(true);
    try {
      if (group === undefined) {
        const { id } = await api.request<PeopleGroup>(peopleGroupsPath, { method: "POST", body: { name } });
        toast("success", `The group “${name}” was created. Add people, and choose what it gives access to.`);
        if (signal.aborted) {
          // The dialog was closed, and the person does something else now.
          onMade?.();
          return;
        }
        onClose();
        await navigate(pageOf({ id, provider: null }));
      } else {
        await api.request(`${peopleGroupsPath}/${group.id}`, { method: "PATCH", body: { name } });
        toast("success", `The group is called “${name}” now.`);
        if (!signal.aborted) {
          onClose();
        }
        onRenamed?.();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The name “${name}” was not saved. ${describeError(error)}`);
      }
      setErrors(toFormErrors(error, { invalid_name: "name", name_taken: "name" }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name." })}
      onSubmit={(values) => {
        void save(values);
      }}
    >
      <FormFields saving={pending}>
        <TextField
          name="name"
          label="Name"
          autoComplete="off"
          maxLength={100}
          defaultValue={group?.name}
          data-autofocus
        />
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          {group === undefined ? "Create group" : "Rename"}
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}
