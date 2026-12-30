import { useEffect, useMemo, useState } from "react";
import { useLocation } from "react-router";

import { createApiClient } from "../api/client";
import type { ApiError } from "../api/errors";
import { isAborted } from "../api/errors";
import { describeError, toApiError, toFormErrors } from "../api/failures";
import { useLatest, usePageNavigate } from "../app/late";
import { LinkButton } from "../app/LinkButton";
import { EntryLayout } from "../screens/EntryLayout";
import { minPasswordLength, passwordProblem } from "../screens/passwords";
import {
  Button,
  Checkbox,
  ErrorState,
  Form,
  type FormErrors,
  FormFields,
  LoadingState,
  PasswordField,
  textOf,
} from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { SecondFactorStep, stepTitles } from "./SecondFactorStep";
import { usePasswordSignIn } from "./usePasswordSignIn";

interface Owner {
  email: string;
  name: string;
  /** Whether saving the password also disconnects sign-in providers, unless the person decides otherwise. */
  disconnects_providers: boolean;
}

type Status =
  | { state: "checking" }
  | { state: "unknown"; error: ApiError }
  | { state: "invalid" }
  | { state: "valid"; owner: Owner }
  | { state: "done"; owner: Owner };

const isInvalid = (error: unknown) => toApiError(error).code === "invalid_password_link";

/** Where a link leads, from an administrator or by email. Its token is after the #, which browsers send to nobody. */
export function ChoosePasswordPage() {
  usePageTitle("Choose a password");
  const token = useLocation().hash.slice(1);
  return <ChoosePassword key={token} token={token} />;
}

function ChoosePassword({ token }: { token: string }) {
  const navigate = usePageNavigate();
  const checks = useLatest();
  const api = useMemo(() => createApiClient({ onSignedOut: () => undefined }), []);
  const [status, setStatus] = useState<Status>(token === "" ? { state: "invalid" } : { state: "checking" });
  const [attempt, setAttempt] = useState(0);
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  const [isSignedIn, setIsSignedIn] = useState(false);
  // An ordinary sign-in with the new password, so the server asks for whatever it asks everyone.
  const signIn = usePasswordSignIn(api, () => {
    setIsSignedIn(true);
    void navigate("/", { replace: true });
  });

  useEffect(() => {
    if (token === "") {
      return;
    }
    const signal = checks.begin();
    api.request<Owner>("/api/password-link/check", { method: "POST", body: { token }, signal }).then(
      (owner) => {
        if (!signal.aborted) {
          setStatus({ state: "valid", owner });
        }
      },
      (error: unknown) => {
        if (!isAborted(error, signal)) {
          setStatus(isInvalid(error) ? { state: "invalid" } : { state: "unknown", error: toApiError(error) });
        }
      },
    );
    return checks.stop;
  }, [api, checks, token, attempt]);

  async function choose(owner: Owner, values: FormData) {
    const password = textOf(values, "password");
    setPending(true);
    try {
      await api.request("/api/password-link", {
        method: "POST",
        body: {
          token,
          password,
          ...(owner.disconnects_providers ? { disconnect_providers: values.has("disconnect_providers") } : {}),
        },
      });
      setErrors(undefined);
      const isFree = await isNobodySignedIn();
      setStatus({ state: "done", owner });
      if (isFree) {
        signIn.submitPassword({ email: owner.email, password });
      }
    } catch (error) {
      if (isInvalid(error)) {
        setStatus({ state: "invalid" });
      } else {
        setErrors(toFormErrors(error, { invalid_password: "password" }));
      }
    }
    setPending(false);
  }

  /** Somebody else can be signed in at this browser, such as the administrator who made the link. That does not end without a question. */
  async function isNobodySignedIn() {
    try {
      await api.request("/api/account");
      return false;
    } catch (error) {
      return toApiError(error).code === "sign_in_required";
    }
  }

  /** Whoever else is signed in at this browser would otherwise stay signed in. */
  async function goToSignIn() {
    setPending(true);
    try {
      await api.request("/api/session", { method: "DELETE" });
      await navigate("/");
    } catch (error) {
      setErrors({ form: describeError(error) });
      setPending(false);
    }
  }

  switch (status.state) {
    case "checking":
      return (
        <main>
          <LoadingState>Checking the link</LoadingState>
        </main>
      );
    case "unknown":
      return (
        <main>
          <ErrorState
            title="The link could not be checked"
            requestId={status.error.requestId}
            action={
              <Button
                onClick={() => {
                  setStatus({ state: "checking" });
                  setAttempt(attempt + 1);
                }}
              >
                Try again
              </Button>
            }
          >
            {status.error.message}
          </ErrorState>
        </main>
      );
    case "invalid":
      return (
        <EntryLayout
          title="This link does not work"
          focusTitle
          description="A link works once, within 24 hours, or within one hour if you requested it on the sign-in page. A newer link from an administrator replaces it. Check that you opened the complete link, or ask for a new one."
        >
          <p>
            <LinkButton to="/">Go to the sign-in</LinkButton>
          </p>
        </EntryLayout>
      );
    case "valid": {
      const { owner } = status;
      return (
        <EntryLayout
          title="Choose a password"
          description={
            <>
              For {owner.name}. You sign in with <strong>{owner.email}</strong>.
            </>
          }
        >
          <Form
            pending={pending}
            errors={errors}
            validate={(values): Record<string, string> => {
              const problem = passwordProblem(textOf(values, "password"));
              return problem === undefined ? {} : { password: problem };
            }}
            onSubmit={(values) => {
              void choose(owner, values);
            }}
          >
            {/* Tells password managers which account it is. */}
            <input type="text" autoComplete="username" value={owner.email} readOnly hidden />
            <FormFields saving={pending}>
              <PasswordField
                name="password"
                label="New password"
                autoComplete="new-password"
                hint={`At least ${String(minPasswordLength)} characters. A few unrelated words work well.`}
              />
              {owner.disconnects_providers && (
                <Checkbox
                  name="disconnect_providers"
                  label="Also disconnect my sign-in providers"
                  defaultChecked
                  hint="If someone else knew your password, that person can have connected one. You can connect yours again in your account."
                />
              )}
            </FormFields>
            <Button type="submit" variant="primary" pending={pending}>
              Save password
            </Button>
          </Form>
        </EntryLayout>
      );
    }
    case "done":
      if (signIn.step.name !== "password") {
        return (
          <EntryLayout title={stepTitles[signIn.step.name]} focusTitle>
            <SecondFactorStep key={signIn.step.name} {...signIn} />
          </EntryLayout>
        );
      }
      if (signIn.pending || isSignedIn) {
        return (
          <main>
            <LoadingState>Signing you in</LoadingState>
          </main>
        );
      }
      return (
        <EntryLayout
          title="Your password is saved"
          focusTitle
          description={
            <>
              Sign in with <strong>{status.owner.email}</strong> and your new password. The link does not work any more.
            </>
          }
        >
          <Form
            pending={pending}
            errors={errors ?? signIn.errors}
            onSubmit={() => {
              void goToSignIn();
            }}
          >
            <Button type="submit" variant="primary" pending={pending}>
              Sign in
            </Button>
          </Form>
        </EntryLayout>
      );
  }
}
