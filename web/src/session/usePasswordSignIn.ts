import { useState } from "react";

import type { ApiClient } from "../api/client";
import { toApiError, toFormErrors } from "../api/failures";
import type { Account, SecondFactorSetup } from "../api/types";
import type { SignInValues } from "../screens/SignInScreen";
import type { FormErrors } from "../ui";

/** Where someone is who signs in with a password. Only the last step has a session. */
export type SignInStep =
  | { name: "password" }
  | { name: "code"; values: SignInValues }
  | { name: "setup"; values: SignInValues; setup: SecondFactorSetup }
  | { name: "recovery"; user: Account; codes: readonly string[] };

/**
 * Signs in with a password and, if the server asks for it, a second factor. The server keeps nothing between the steps, so the
 * password stays here and is sent again with the code.
 */
export function usePasswordSignIn(api: ApiClient, onSignedIn: (user: Account) => void) {
  const [step, setStep] = useState<SignInStep>({ name: "password" });
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const restart = (problem?: FormErrors) => {
    setStep({ name: "password" });
    setErrors(problem);
  };

  async function send(values: SignInValues, proof: { code?: string; ticket?: string }) {
    const { recovery_codes: codes, ...user } = await api.request<Account & { recovery_codes?: readonly string[] }>(
      "/api/session",
      { method: "POST", body: { ...values, ...proof } },
    );
    if (codes === undefined) {
      onSignedIn(user);
    } else {
      setStep({ name: "recovery", user, codes });
    }
  }

  async function attempt(work: () => Promise<void>, onFailure: (error: unknown) => void) {
    setPending(true);
    setErrors(undefined);
    try {
      await work();
    } catch (error) {
      onFailure(error);
    }
    setPending(false);
  }

  const submitPassword = (values: SignInValues) => {
    void attempt(
      async () => {
        try {
          await send(values, {});
        } catch (error) {
          const { code } = toApiError(error);
          if (code === "second_factor_required") {
            setStep({ name: "code", values });
          } else if (code === "second_factor_setup_required") {
            setStep({
              name: "setup",
              values,
              setup: await api.request<SecondFactorSetup>("/api/second-factor", { method: "POST", body: values }),
            });
          } else {
            throw error;
          }
        }
      },
      (error) => {
        restart(toFormErrors(error));
      },
    );
  };

  const submitCode = (code: string) => {
    if (step.name !== "code" && step.name !== "setup") {
      return;
    }
    const proof = step.name === "setup" ? { code, ticket: step.setup.ticket } : { code };
    void attempt(
      () => send(step.values, proof),
      (error) => {
        // Anything about the password or the setup needs the first step again.
        if (["invalid_credentials", "setup_expired", "second_factor_required"].includes(toApiError(error).code)) {
          restart(toFormErrors(error));
        } else {
          setErrors(
            toFormErrors(error, { wrong_code: "code", codes_stopped: "code", second_factor_unreadable: "code" }),
          );
        }
      },
    );
  };

  return {
    step,
    pending,
    errors,
    submitPassword,
    submitCode,
    restart: () => {
      restart();
    },
    finish: onSignedIn,
  };
}
