import { useState } from "react";

import { useSession } from "../session/session";
import { PasswordField, textOf, useFieldError } from "../ui";
import { CodeField } from "./CodeField";

/** The errors about these fields, by the code of the error. */
export const proofErrorFields = {
  wrong_password: "password",
  wrong_code: "code",
  code_used: "code",
  codes_stopped: "code",
  second_factor_required: "code",
  second_factor_unreadable: "code",
};

/** What has to be filled in, of the fields that the form shows. */
export const proofRequired = (values: FormData) => ({
  ...(values.has("password") ? { password: "Enter your password." } : {}),
  ...(values.has("code") ? { code: "Enter a code." } : {}),
});

/** What the request takes of them. */
export const proofOf = (values: FormData): { password?: string; code?: string } => ({
  ...(values.has("password") ? { password: textOf(values, "password") } : {}),
  ...(values.has("code") ? { code: textOf(values, "code") } : {}),
});

/**
 * The password of the person, and a code if they have a second factor, so that nobody can add a way in for themselves at an open browser.
 * `needsCode` can be out of date, if they set one up in another tab. Then the server asks for the code, and the field appears.
 */
export function OwnProof({
  label = "Your password in Plotgres",
  needsCode,
  autoFocus = false,
}: {
  label?: string;
  needsCode: boolean;
  autoFocus?: boolean;
}) {
  const { user } = useSession();
  const isMissing = useFieldError("code") !== undefined;
  const [isAsked, setAsked] = useState(false);
  if (isMissing && !isAsked) {
    setAsked(true); // It stays when the error goes.
  }
  return (
    <>
      <input type="text" autoComplete="username" value={user.email} readOnly hidden />
      <PasswordField
        name="password"
        label={label}
        autoComplete="current-password"
        data-autofocus={autoFocus || undefined}
      />
      {(needsCode || isAsked) && <CodeField />}
    </>
  );
}
