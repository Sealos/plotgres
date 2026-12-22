import { type ReactNode, useCallback, useEffect, useMemo, useState } from "react";
import { flushSync } from "react-dom";
import { useNavigate } from "react-router";

import { createApiClient } from "../api/client";
import { type ApiError } from "../api/errors";
import { toApiError, toFormErrors } from "../api/failures";
import type { Account } from "../api/types";
import { useLatest } from "../app/late";
import { isLowerRole } from "../shell/navigation";
import { SetupScreen } from "../screens/SetupScreen";
import { SignInForm, SignInScreen, type SignInValues } from "../screens/SignInScreen";
import { Button, Dialog, ErrorState, type FormErrors, LoadingState, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { clearDrafts } from "./drafts";
import { type Session, SessionContext } from "./session";

type Status =
  | { state: "loading" }
  | { state: "unknown"; error: ApiError }
  | { state: "setup" }
  | { state: "signed-out" }
  /**
   * `ended` while the user has to sign in again. What they were doing stays behind the form.
   * `since` is the time of performance.now() when they did. What failed before does not count.
   */
  | { state: "signed-in"; user: Account; renewals: number; ended: boolean; since: number };

/**
 * Shows its content to signed-in people, and what others need first: the setup or the
 * sign-in. The address does not change, so everyone gets to where they wanted to go.
 */
export function SessionGate({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status>({ state: "loading" });
  const [attempt, setAttempt] = useState(0);
  const navigate = useNavigate();
  const toast = useToast();
  /** Whatever tells more about the session than a check that still runs stops it. */
  const checks = useLatest();

  const api = useMemo(
    () =>
      createApiClient({
        onSignedOut: (sentAt) => {
          checks.stop();
          setStatus((current) =>
            current.state === "signed-in" && sentAt >= current.since ? { ...current, ended: true } : current);
        },
      }),
    [checks],
  );

  useEffect(() => {
    const controller = new AbortController();
    const options = { signal: controller.signal };
    const since = performance.now();
    const find = async (): Promise<Status> => {
      try {
        const user = await api.request<Account>("/api/account", options);
        // Someone else may have signed in from another tab.
        clearDrafts(user.id);
        return { state: "signed-in", user, renewals: 0, ended: false, since };
      } catch (error) {
        controller.signal.throwIfAborted();
        if (toApiError(error).code !== "sign_in_required") {
          throw error;
        }
      }
      const { needed } = await api.request<{ needed: boolean }>("/api/setup", options);
      return { state: needed ? "setup" : "signed-out" };
    };
    find().then(setStatus, (error: unknown) => {
      if (!controller.signal.aborted) {
        setStatus({ state: "unknown", error: toApiError(error) });
      }
    });
    return () => { controller.abort(); };
  }, [api, attempt]);

  const signIn = useCallback((user: Account) => {
    // Unsaved SQL can contain what another person should not see.
    clearDrafts(user.id);
    checks.stop();
    const since = performance.now();
    setStatus((current) => ({
      state: "signed-in",
      user,
      renewals: current.state === "signed-in" ? current.renewals + 1 : 0,
      ended: false,
      since,
    }));
  }, [checks]);

  const signOut = useCallback(async () => {
    try {
      await api.request("/api/session", { method: "DELETE" });
    } catch (error) {
      toast("error", `You are still signed in. ${toApiError(error).message}`);
      return;
    }
    clearDrafts();
    checks.stop();
    // At once, so that no page with unsaved changes can stop the navigation.
    flushSync(() => { setStatus({ state: "signed-out" }); });
    // The next person starts at the beginning, not where this one was.
    await navigate("/", { replace: true });
  }, [api, checks, navigate, toast]);

  const userChanged = useCallback(({ id, email, name, role }: Account) => {
    setStatus((current) => {
      if (current.state !== "signed-in" || current.user.id !== id) {
        return current;
      }
      // The answer can be older than a check that found a lower role. Nobody can raise their own.
      const known = isLowerRole(current.user.role, role) ? current.user.role : role;
      return { ...current, user: { id, email, name, role: known } };
    });
  }, []);

  const user = status.state === "signed-in" ? status.user : undefined;
  const renewals = status.state === "signed-in" ? status.renewals : 0;
  // All tabs share one session. Another tab may have signed out, or signed someone else
  // in, and this one would then act as that person while it shows the page of another.
  useEffect(() => {
    if (user === undefined) {
      return;
    }
    const check = () => {
      const signal = checks.begin();
      const since = performance.now();
      api.request<Account>("/api/account", { signal }).then(
        (current) => {
          if (signal.aborted) {
            return;
          }
          if (current.id !== user.id) {
            clearDrafts(current.id);
          }
          const same =
            current.id === user.id && current.role === user.role && current.name === user.name && current.email === user.email;
          setStatus((before) => {
            // Another user object means that something newer is known, such as a name just saved.
            if (before.state !== "signed-in" || before.user !== user || (same && !before.ended)) {
              return before;
            }
            // Someone signed in again in another tab, so what failed is worth repeating here too.
            const renewals = before.renewals + (before.ended ? 1 : 0);
            return { ...before, user: same ? before.user : current, renewals, ended: false, since };
          });
        },
        () => {
          // An ended session was reported to the client. Anything else will show when it matters.
        },
      );
    };
    window.addEventListener("focus", check);
    return () => { window.removeEventListener("focus", check); };
  }, [api, checks, user]);

  const ended = status.state === "signed-in" && status.ended;
  const session = useMemo<Session | undefined>(
    () => user && { user, api, renewals, ended, signOut, userChanged },
    [user, api, renewals, ended, signOut, userChanged],
  );

  const authenticate = async (path: string, values: object) => {
    signIn(await api.request<Account>(path, { method: "POST", body: values }));
  };

  switch (status.state) {
    case "loading":
      return <main><LoadingState>Opening Plotgres</LoadingState></main>;
    case "unknown":
      return (
        <main>
          <ErrorState
            title="Plotgres cannot be opened"
            requestId={status.error.requestId}
            action={
              <Button
                onClick={() => {
                  setStatus({ state: "loading" });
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
    case "setup":
      return (
        <SetupPage
          onSubmit={(values) => authenticate("/api/setup", values)}
          onAlreadyDone={() => { setStatus({ state: "signed-out" }); }}
        />
      );
    case "signed-out":
      return <SignInPage onSubmit={(values) => authenticate("/api/session", values)} />;
    case "signed-in":
      return (
        <SessionContext value={session}>
          {/* Another user must not find what the previous one left on the screen. */}
          <div key={status.user.id} style={{ display: "contents" }}>{children}</div>
          <Dialog open={status.ended} title="Your session has ended" dismissible={false} onClose={() => undefined}>
            <p>Sign in again to continue. Nothing on this page was lost.</p>
            <SignInAgain email={status.user.email} onSubmit={(values) => authenticate("/api/session", values)} />
          </Dialog>
        </SessionContext>
      );
  }
}

/** Runs one attempt at a time and keeps its errors. */
function useAttempt<Values>(submit: (values: Values) => Promise<void>, toErrors: (error: unknown) => FormErrors) {
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  return {
    pending,
    errors,
    onSubmit: (values: Values) => {
      setPending(true);
      submit(values)
        .catch((error: unknown) => { setErrors(toErrors(error)); })
        .finally(() => { setPending(false); });
    },
  };
}

function SetupPage({
  onSubmit,
  onAlreadyDone,
}: {
  onSubmit: (values: object) => Promise<void>;
  onAlreadyDone: () => void;
}) {
  usePageTitle("Set up");
  const attempt = useAttempt(onSubmit, (error) => {
    if (toApiError(error).code === "setup_complete") {
      onAlreadyDone();
    }
    return toFormErrors(error, {
      invalid_setup_token: "token",
      invalid_name: "name",
      invalid_email: "email",
      invalid_password: "password",
    });
  });
  return <SetupScreen {...attempt} />;
}

type SignIn = (values: SignInValues) => Promise<void>;

function SignInPage({ onSubmit }: { onSubmit: SignIn }) {
  usePageTitle("Sign in");
  return <SignInScreen {...useAttempt(onSubmit, toFormErrors)} />;
}

function SignInAgain({ email, onSubmit }: { email: string; onSubmit: SignIn }) {
  return <SignInForm email={email} {...useAttempt(onSubmit, toFormErrors)} />;
}
