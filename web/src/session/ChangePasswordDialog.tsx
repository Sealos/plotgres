import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { minPasswordLength, passwordProblem } from "../screens/passwords";
import { Button, Dialog, Form, type FormErrors, PasswordField, requireFields, textOf, useToast } from "../ui";
import { useSession } from "./session";

export function ChangePasswordDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} title="Change password">
      <ChangePasswordForm onClose={onClose} />
    </Dialog>
  );
}

function ChangePasswordForm({ onClose }: { onClose: () => void }) {
  const { api, user } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function change(values: FormData) {
    setPending(true);
    try {
      await api.request("/api/account/password", {
        method: "PUT",
        body: { current_password: textOf(values, "current"), new_password: textOf(values, "new") },
      });
      onClose();
      toast("success", "Password changed. Other browsers were signed out.");
    } catch (error) {
      setErrors(toFormErrors(error, { wrong_password: "current", invalid_password: "new" }));
      setPending(false);
    }
  }

  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => {
        const problems = requireFields(values, { current: "Enter your current password." });
        const problem = passwordProblem(textOf(values, "new"));
        return problem === undefined ? problems : { ...problems, new: problem };
      }}
      onSubmit={(values) => { void change(values); }}
    >
      {/* Tells password managers which account it is. */}
      <input type="text" autoComplete="username" value={user.email} readOnly hidden />
      <PasswordField name="current" label="Current password" autoComplete="current-password" />
      <PasswordField
        name="new"
        label="New password"
        autoComplete="new-password"
        hint={`At least ${String(minPasswordLength)} characters. Every other browser is signed out.`}
      />
      <div>
        <Button type="submit" variant="primary" pending={pending}>Change password</Button>
      </div>
    </Form>
  );
}
