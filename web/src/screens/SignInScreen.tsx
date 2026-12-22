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

export function SignInScreen({ onSubmit, pending = false, errors }: SignInScreenProps) {
  return (
    <EntryLayout title="Sign in">
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => requireFields(values, { email: "Enter your email.", password: "Enter your password." })}
        onSubmit={(values) => {
          onSubmit({ email: textOf(values, "email").trim(), password: textOf(values, "password") });
        }}
      >
        <TextField name="email" label="Email" type="email" autoComplete="username" />
        <PasswordField
          name="password"
          label="Password"
          autoComplete="current-password"
          hint="Forgot it? An administrator can set a new one."
        />
        <Button type="submit" variant="primary" pending={pending}>
          Sign in
        </Button>
      </Form>
    </EntryLayout>
  );
}
