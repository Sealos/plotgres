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
}

export function SignInScreen(props: SignInScreenProps) {
  return (
    <EntryLayout title="Sign in">
      <SignInForm {...props} />
    </EntryLayout>
  );
}

/** `email` is that of a person whose session ended. */
export function SignInForm({ email, onSubmit, pending = false, errors }: SignInScreenProps & { email?: string }) {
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
        hint="Forgot it? An administrator can give you a link to choose a new one."
        data-autofocus={email === undefined ? undefined : true}
      />
      <Button type="submit" variant="primary" pending={pending}>
        Sign in
      </Button>
    </Form>
  );
}
