import { useMemo, useState } from "react";

import { createApiClient } from "../api/client";
import { toFormErrors } from "../api/failures";
import { LinkButton } from "../app/LinkButton";
import { EntryLayout } from "../screens/EntryLayout";
import { Button, Form, type FormErrors, FormFields, requireFields, textOf, TextField } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";

/** Asks for a link by email. The answer never says whether there is an account. */
export function ForgotPasswordPage() {
  usePageTitle("Forgotten password");
  const api = useMemo(() => createApiClient({ onSignedOut: () => undefined }), []);
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [asked, setAsked] = useState<string>();

  async function ask(email: string) {
    setPending(true);
    try {
      await api.request("/api/password-reset", { method: "POST", body: { email } });
      setAsked(email);
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_email: "email" }));
    }
    setPending(false);
  }

  if (asked !== undefined) {
    return (
      <EntryLayout
        title="Check your email"
        focusTitle
        description={
          <>
            If there is an account for <strong>{asked}</strong>, a link to choose a new password is on its way. It works
            once, within one hour.
          </>
        }
      >
        <p>Nothing arrived after a few minutes? Look in the spam folder, or ask an administrator for a link.</p>
        <p>
          <LinkButton to="/">Go to the sign-in</LinkButton>
        </p>
      </EntryLayout>
    );
  }
  return (
    <EntryLayout
      title="Forgot your password?"
      description="Plotgres sends you a link to choose a new one. Until you use it, the old one stays."
    >
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => requireFields(values, { email: "Enter your email." })}
        onSubmit={(values) => {
          void ask(textOf(values, "email").trim());
        }}
      >
        <FormFields saving={pending}>
          <TextField
            name="email"
            label="Email"
            type="email"
            autoComplete="username"
            hint="The address you sign in with."
          />
        </FormFields>
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            Send link
          </Button>{" "}
          <LinkButton variant="quiet" to="/">
            Cancel
          </LinkButton>
        </div>
      </Form>
    </EntryLayout>
  );
}
