import { Button, Form, type FormErrors, PasswordField, requireFields, textOf, TextField } from "../ui";
import { EntryLayout } from "./EntryLayout";

export interface SetupValues {
  token: string;
  name: string;
  email: string;
  password: string;
}

interface SetupScreenProps {
  onSubmit: (values: SetupValues) => void;
  pending?: boolean;
  errors?: FormErrors | undefined;
}

const minPasswordLength = 12;

/** The first screen of a new instance: creates its first administrator. */
export function SetupScreen({ onSubmit, pending = false, errors }: SetupScreenProps) {
  return (
    <EntryLayout
      title="Set up Plotgres"
      description="Create the first administrator. You can add other users afterwards."
    >
      <Form
        pending={pending}
        errors={errors}
        validate={(values) => {
          const problems = requireFields(values, {
            token: "Enter the setup token from the server log.",
            name: "Enter your name.",
            email: "Enter your email.",
            password: "Choose a password.",
          });
          if (problems.password === undefined && Array.from(textOf(values, "password")).length < minPasswordLength) {
            problems.password = `Use at least ${String(minPasswordLength)} characters.`;
          }
          return problems;
        }}
        onSubmit={(values) => {
          onSubmit({
            token: textOf(values, "token").trim(),
            name: textOf(values, "name").trim(),
            email: textOf(values, "email").trim(),
            password: textOf(values, "password"),
          });
        }}
      >
        <TextField
          name="token"
          label="Setup token"
          code
          autoComplete="off"
          spellCheck={false}
          hint="Plotgres prints it in the server log when it starts. Use the newest one: it proves that this server is yours."
        />
        <TextField name="name" label="Your name" autoComplete="name" />
        <TextField name="email" label="Email" type="email" autoComplete="username" />
        <PasswordField
          name="password"
          label="Password"
          autoComplete="new-password"
          hint={`At least ${String(minPasswordLength)} characters. A few unrelated words work well.`}
        />
        <Button type="submit" variant="primary" pending={pending}>
          Create administrator
        </Button>
      </Form>
    </EntryLayout>
  );
}
