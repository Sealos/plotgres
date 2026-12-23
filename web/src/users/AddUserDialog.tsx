import { useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { PasswordLink, UserAccount } from "../api/types";
import { useLatest } from "../app/late";
import { useSession } from "../session/session";
import { useSignInMethods } from "../session/useSignInMethods";
import { Button, Checkbox, Dialog, Form, type FormErrors, FormFields, requireFields, Select, textOf, TextField, useToast } from "../ui";
import type { NewPasswordLink } from "./PasswordLinkDialog";
import { roleOptions, userErrorFields } from "./users";

interface AddUserDialogProps {
  open: boolean;
  /** Whether the server can send email. */
  canEmail: boolean;
  onClose: () => void;
  /**
   * `closed` if that happened meanwhile: the person does something else now. There is no link
   * then, and also not if it was sent or passwords are turned off.
   */
  onAdded: (created: NewPasswordLink | undefined, closed: boolean) => void;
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
    const sends = values.has("send_email");
    setPending(true);
    try {
      const { name, email, password_link: link } = await api.request<UserAccount & { password_link?: PasswordLink }>("/api/users", {
        method: "POST",
        body: {
          name: textOf(values, "name").trim(),
          email: textOf(values, "email").trim(),
          role: textOf(values, "role"),
          ...(sends ? { send_email: true } : {}),
        },
      });
      if (link === undefined) {
        toast("success", `${name} was added. ${
          !sends ? "They sign in through a provider with this email."
            : passwords ? `A link to choose a password is on its way to ${email}.`
            : `An email that says how to sign in is on its way to ${email}.`
        }`);
      } else if (signal.aborted) {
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
          hint={(passwords ? "They sign in with it." : "Use the one that they have at the provider, which connects them.")
            + (canEmail ? "" : passwords ? " Plotgres sends nothing there: you get a link to give to them." : " Plotgres sends nothing there.")}
        />
        <Select name="role" label="Role" defaultValue="viewer" options={roleOptions} />
        {canEmail && (
          <Checkbox
            name="send_email"
            label={passwords ? "Send the link by email" : "Tell them by email"}
            defaultChecked
            hint={passwords ? "They choose a password with it. Otherwise you get it, to give to them." : "The message says how to sign in."}
          />
        )}
      </FormFields>
      <div>
        <Button type="submit" variant="primary" pending={pending}>Add user</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}
