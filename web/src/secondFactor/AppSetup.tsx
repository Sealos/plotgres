import type { SecondFactorSetup } from "../api/types";
import { Button, Form, type FormErrors, requireFields, textOf, TextField } from "../ui";
import { QrCode } from "./QrCode";
import styles from "./secondFactor.module.css";

/** Brings the secret into an app, and asks for a code that proves it. */
export function AppSetup({
  setup,
  onSubmit,
  pending,
  errors,
}: {
  setup: SecondFactorSetup;
  onSubmit: (code: string) => void;
  pending: boolean;
  errors?: FormErrors | undefined;
}) {
  return (
    <Form
      pending={pending}
      errors={errors}
      validate={(values) => requireFields(values, { code: "Enter the code that the app shows." })}
      onSubmit={(values) => {
        onSubmit(textOf(values, "code"));
      }}
    >
      <p>
        Scan this with an authenticator app on your phone. Any app for codes works, and so do many password managers.
      </p>
      <QrCode text={setup.address} label="QR code for the authenticator app" />
      <p>
        Or enter this key there: <code className={styles.secret}>{setup.secret.match(/.{1,4}/g)?.join(" ")}</code>, or{" "}
        <a href={setup.address}>open it in an app on this device</a>.
      </p>
      <TextField
        name="code"
        label="Code that the app shows"
        code
        inputMode="numeric"
        autoComplete="one-time-code"
        hint="This proves that the app has the key. Nothing is stored until then."
        data-autofocus
      />
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          Turn on
        </Button>
      </div>
    </Form>
  );
}
