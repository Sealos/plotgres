import { AppSetup } from "../secondFactor/AppSetup";
import { CodeField } from "../secondFactor/CodeField";
import { RecoveryCodes } from "../secondFactor/RecoveryCodes";
import { Button, Form, requireFields, textOf } from "../ui";
import type { SignInStep, usePasswordSignIn } from "./usePasswordSignIn";

export const stepTitles: Record<Exclude<SignInStep["name"], "password">, string> = {
  code: "Enter your code",
  setup: "Set up two-factor authentication",
  recovery: "Store your recovery codes",
};

/** What comes after the password. */
export function SecondFactorStep({
  step,
  pending,
  errors,
  submitCode,
  restart,
  finish,
}: ReturnType<typeof usePasswordSignIn>) {
  switch (step.name) {
    case "password":
      return null;
    case "code":
      return (
        <Form
          pending={pending}
          errors={errors}
          validate={(values) => requireFields(values, { code: "Enter a code." })}
          onSubmit={(values) => {
            submitCode(textOf(values, "code"));
          }}
        >
          <CodeField autoFocus />
          <Button type="submit" variant="primary" pending={pending}>
            Sign in
          </Button>
          <Button variant="quiet" onClick={restart}>
            Back
          </Button>
          <p>No phone and no recovery code? An administrator can reset your two-factor authentication.</p>
        </Form>
      );
    case "setup":
      return (
        <>
          <p>This server asks everyone who has a password for a code from an app too.</p>
          <AppSetup setup={step.setup} pending={pending} errors={errors} onSubmit={submitCode} />
        </>
      );
    case "recovery":
      return (
        <RecoveryCodes
          codes={step.codes}
          onDone={() => {
            finish(step.user);
          }}
        />
      );
  }
}
