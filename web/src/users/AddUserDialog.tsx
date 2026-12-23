import { useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { PasswordLink, UserAccount } from "../api/types";
import { useLatest } from "../app/late";
import { useSession } from "../session/session";
<<<<<<< HEAD
import { useSignInMethods } from "../session/useSignInMethods";
import { Button, Dialog, Form, type FormErrors, FormFields, requireFields, Select, textOf, TextField, useToast } from "../ui";
=======
import { Button, Checkbox, Dialog, Form, type FormErrors, FormFields, requireFields, Select, textOf, TextField, useToast } from "../ui";
>>>>>>> origin/email-delivery
import type { NewPasswordLink } from "./PasswordLinkDialog";
import { roleOptions, userErrorFields } from "./users";

interface AddUserDialogProps {
  open: boolean;
  /** Whether the server can send the link by email. */
  canEmail: boolean;
  onClose: () => void;
<<<<<<< HEAD
  /**
   * `closed` if that happened meanwhile: the person does something else now. There is no link
   * then, and also not if passwords are turned off.
   */
  onAdded: (created: NewPasswordLink | undefined, closed: boolean) => void;
=======
  /** With a link to show, unless it was sent or the dialog was closed meanwhile. */
  onAdded: (created: NewPasswordLink | undefined) => void;
>>>>>>> origin/email-delivery
  /** The role does not allow it any more. */
  onRefused: (error: ApiError) => void;
}

export function AddUserDialog({ open, ...props }: AddUserDialogProps) {
  return (
    <Dialog open={open} title="Add a user" onClose={props.onClose}>
      <AddUserForm {...props} />
    </Dialog>
  );
}

function AddUserForm({ canEmail, onClose, onAdded, onRefused }: Omit<AddUserDialogProps, "open">) {
  const { api } = useSession();
  const toast = useToast();
  const attempt = useLatest();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const passwords = useSignInMethods().methods?.password !== false;

  async function add(values: FormData) {
    const signal = attempt.begin();
    setPending(true);
    try {
<<<<<<< HEAD
      const { name, password_link: link } = await api.request<UserAccount & { password_link?: PasswordLink }>("/api/users", {
=======
      const { name, email, password_link: link } = await api.request<UserAccount & { password_link?: PasswordLink }>("/api/users", {
>>>>>>> origin/email-delivery
        method: "POST",
        body: {
          name: textOf(values, "name").trim(),
          email: textOf(values, "email").trim(),
          role: textOf(values, "role"),
          ...(values.has("send_email") ? { send_email: true } : {}),
        },
      });
      if (link === undefined) {
<<<<<<< HEAD
        toast("success", `${name} was added. They sign in through a provider with this email.`);
      } else if (signal.aborted) {
=======
        toast("success", `${name} was added. A link to choose a password is on its way to ${email}.`);
        if (!signal.aborted) {
          onClose();
        }
        onAdded(undefined);
        return;
      }
      if (signal.aborted) {
>>>>>>> origin/email-delivery
        toast("success", `${name} was added, but the link was not shown. Make a new one on their page.`);
      }
      onAdded(signal.aborted || link === undefined ? undefined : { name, link }, signal.aborted);
    } catch (error) {
      if (signal.aborted) {
        toast("error", `${textOf(values, "name").trim()} was not added. ${describeError(error)}`);
      }
      setErrors(toFormErrors(error, userErrorFields));
      setPending(false);
      const failure = toApiError(error);
      if (failure.status === 403) {
        onRefused(failure);
      }
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { name: "Enter a name.", email: "Enter an email." })}
      onSubmit={(values) => { void add(values); }}
    >
      <FormFields saving={pending}>
        <TextField name="name" label="Name" autoComplete="off" data-autofocus />
        <TextField
          name="email"
          label="Email"
          type="email"
          autoComplete="off"
<<<<<<< HEAD
          hint={passwords
            ? "They sign in with it. Plotgres sends nothing there: you get a link to give to them."
            : "Use the one that they have at the provider, which connects them. Plotgres sends nothing there."}
=======
          hint={canEmail ? "They sign in with it." : "They sign in with it. Plotgres sends nothing there: you get a link to give to them."}
>>>>>>> origin/email-delivery
        />
        <Select name="role" label="Role" defaultValue="viewer" options={roleOptions} />
        {canEmail && (
          <Checkbox name="send_email" label="Send the link by email" defaultChecked hint="They choose a password with it. Otherwise you get it, to give to them." />
        )}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>Add user</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}
