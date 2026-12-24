import { useSession } from "../session/session";
import { PasswordField } from "../ui";
import { CodeField } from "./CodeField";

/** The errors about these fields, by the code of the error. */
export const proofErrorFields = { wrong_password: "password", wrong_code: "code", codes_stopped: "code", second_factor_required: "code", second_factor_unreadable: "code" };

/** What has to be filled in. */
export const proofRequired = (needsCode: boolean) => ({ password: "Enter your password.", ...(needsCode ? { code: "Enter a code." } : {}) });

/** The password of the person, and a code if they have a second factor, so that nobody can add a way in for themselves at an open browser. */
export function OwnProof({ label = "Your password in Plotgres", needsCode, autoFocus = false }: { label?: string; needsCode: boolean; autoFocus?: boolean }) {
  const { user } = useSession();
  return (
    <>
      <input type="text" autoComplete="username" value={user.email} readOnly hidden />
      <PasswordField name="password" label={label} autoComplete="current-password" data-autofocus={autoFocus || undefined} />
      {needsCode && <CodeField />}
    </>
  );
}
