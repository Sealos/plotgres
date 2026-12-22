import { useState } from "react";

import { toFormErrors } from "../api/failures";
import type { PasswordLink, UserAccount } from "../api/types";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, requireFields, Select, textOf, TextField } from "../ui";
import type { NewPasswordLink } from "./PasswordLinkDialog";
import { roleOptions, userErrorFields } from "./users";

interface AddUserDialogProps {
  open: boolean;
  onClose: () => void;
  onAdded: (created: NewPasswordLink) => void;
}

export function AddUserDialog({ open, ...props }: AddUserDialogProps) {
  return (
    <Dialog open={open} title="Add a user" onClose={props.onClose}>
      <AddUserForm {...props} />
    </Dialog>
  );
}

function AddUserForm({ onClose, onAdded }: Omit<AddUserDialogProps, "open">) {
  const { api } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function add(values: FormData) {
    setPending(true);
    try {
      const { name, password_link: link } = await api.request<UserAccount & { password_link: PasswordLink }>("/api/users", {
        method: "POST",
        body: { name: textOf(values, "name").trim(), email: textOf(values, "email").trim(), role: textOf(values, "role") },
      });
      onAdded({ name, link });
    } catch (error) {
      setErrors(toFormErrors(error, userErrorFields));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name.", email: "Enter an email." })}
      onSubmit={(values) => { void add(values); }}
    >
      <TextField name="name" label="Name" autoComplete="off" data-autofocus />
      <TextField
        name="email"
        label="Email"
        type="email"
        autoComplete="off"
        hint="They sign in with it. Plotgres sends nothing there: you get a link to give to them."
      />
      <Select name="role" label="Role" defaultValue="viewer" options={roleOptions} />
      <div>
        <Button type="submit" variant="primary" pending={pending}>Add user</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}
