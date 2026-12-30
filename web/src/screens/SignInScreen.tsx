import { Link } from "react-router";

import type { SignInMethods } from "../api/types";
import { ProviderLinks, ProvidersFailed } from "../session/ProviderLinks";
import { Button, Form, type FormErrors, PasswordField, requireFields, textOf, TextField } from "../ui";
import { EntryLayout } from "./EntryLayout";

export interface SignInValues {
  email: string;
  password: string;
}

interface SignInScreenProps {
  onSubmit: (values: SignInValues) => void;
  pending?: boolean;
  errors?: FormErrors | undefined;
  /** Whether people can get a link for a new password by email. */
  passwordReset?: boolean | undefined;
}

export const passwordOnly: SignInMethods = { password: true, providers: [] };

/** `methods` is undefined until they are known, and `retry` if that worked. `returnTo` is where a provider leads back to. */
export function SignInScreen({
  methods,
  retry,
  returnTo = "/",
  ...props
}: SignInScreenProps & {
  methods: SignInMethods | undefined;
  retry?: (() => void) | undefined;
  returnTo?: string;
}) {
  return (
    <EntryLayout title="Sign in">
      {methods?.password === true && <SignInForm {...props} />}
      {methods !== undefined && (
        <ProviderLinks providers={methods.providers} returnTo={returnTo} alternative={methods.password} />
      )}
      <ProvidersFailed retry={retry} />
    </EntryLayout>
  );
}

/** `email` is that of a person whose session ended. Links must not leave the page behind the form. */
export function SignInForm({
  email,
  onSubmit,
  pending = false,
  errors,
  passwordReset = false,
}: SignInScreenProps & { email?: string }) {
  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { email: "Enter your email.", password: "Enter your password." })}
      onSubmit={(values) => {
        onSubmit({ email: textOf(values, "email").trim(), password: textOf(values, "password") });
      }}
    >
      <TextField name="email" label="Email" type="email" autoComplete="username" defaultValue={email} />
      <PasswordField
        name="password"
        label="Password"
        autoComplete="current-password"
        hint={
          passwordReset ? (
            <>
              Forgot it?{" "}
              <Link to="/forgot-password" target={email === undefined ? undefined : "_blank"}>
                Get a link by email
              </Link>
            </>
          ) : (
            "Forgot it? An administrator can give you a link to choose a new one."
          )
        }
        data-autofocus={email === undefined ? undefined : true}
      />
      <Button type="submit" variant="primary" pending={pending}>
        Sign in
      </Button>
    </Form>
  );
}
