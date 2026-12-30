import { type ReactNode, useCallback, useEffect, useLayoutEffect, useMemo, useState } from "react";
import { flushSync } from "react-dom";
import { matchPath, useLocation, useNavigate } from "react-router";

import { forgetAhead, sentAhead } from "../api/ahead";
import { type ApiClient, createApiClient } from "../api/client";
import { type ApiError } from "../api/errors";
import { toApiError, toFormErrors } from "../api/failures";
import type { Account } from "../api/types";
import { useLatest } from "../app/late";
import { useRetry } from "../app/useRetry";
import { inDemo } from "../demo";
import { isLowerRole } from "../shell/navigation";
import { SetupScreen } from "../screens/SetupScreen";
import { EntryLayout } from "../screens/EntryLayout";
import { passwordOnly, SignInForm, SignInScreen } from "../screens/SignInScreen";
import { Button, Dialog, ErrorState, type FormErrors, LoadingState, ToastProvider } from "../ui";
import { showColors } from "../theme/colors";
import { usePageTitle } from "../ui/usePageTitle";
import { accountPath } from "./account";
import { announceSignOut, clearDrafts, endSession, noticeSignOut, seeSession, signOutKey } from "./drafts";
import { ProviderLinks, ProvidersFailed } from "./ProviderLinks";
import { type AccountAnswer, accountFrom, ownerOf } from "./look";
import { type Session, SessionContext } from "./session";
import { SecondFactorStep, stepTitles } from "./SecondFactorStep";
import { usePasswordSignIn } from "./usePasswordSignIn";
import { useSignInMethods } from "./useSignInMethods";

type Status =
  | { state: "loading" }
  | { state: "unknown"; error: ApiError }
  | { state: "setup" }
  /** `passwordReset` is whether the server can send a link for a new password, if that is known. */
  | { state: "signed-out"; passwordReset?: boolean | undefined }
  /**
   * `ended` while the user has to sign in again. What they were doing stays behind the form.
   */
  | {
      state: "signed-in";
      user: Account;
      renewals: number;
      ended: boolean;
      /** As whom somebody looked until just now. */ lookedAs?: string | undefined;
    };

/** What the server says to people who are not signed in. */
interface SetupState {
  needed: boolean;
  password_reset?: boolean;
}

/** Knows since when the session works, in the time of performance.now(). What failed before is about an earlier one. */
function createSessionClock() {
  let since = -Infinity;
  return {
    worksSince: (time: number) => {
      since = time;
    },
    isEarlier: (time: number) => time < since,
  };
}

/**
 * On while somebody sets up a second factor in the form over the page. Its last step has a session already, but shows codes that
 * nobody sees again, so nothing else may close it.
 */
function createFlag() {
  let on = false;
  return {
    turn: (next: boolean) => {
      on = next;
    },
    isOn: () => on,
  };
}

/**
 * Shows its content to signed-in people, and what others need first: the setup or the
 * sign-in. The address does not change, so everyone gets to where they wanted to go.
 */
export function SessionGate({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status>({ state: "loading" });
  const [attempt, setAttempt] = useState(0);
  const navigate = useNavigate();
  /** Whatever tells more about the session than a check that still runs stops it. */
  const checks = useLatest();
  /** Finding out who is signed in, for as long as nobody is known to be. */
  const finding = useLatest();
  const [clock] = useState(createSessionClock);
  const [settingUp] = useState(createFlag);

  /**
   * If someone signed out in another tab, nothing of this one may stay, whoever is signed
   * in by now. Returns whether that is so. A session that only expired keeps everything.
   */
  const followSignOut = useCallback(() => {
    if (!noticeSignOut()) {
      return false;
    }
    checks.stop();
    showColors(undefined);
    // At once, so that no page with unsaved changes can stop the navigation.
    flushSync(() => {
      setStatus({ state: "loading" });
    });
    void navigate("/", { replace: true });
    setAttempt((count) => count + 1);
    return true;
  }, [checks, navigate]);

  const onSignedOut = useCallback(
    (sentAt: number) => {
      if (clock.isEarlier(sentAt) || followSignOut()) {
        return;
      }
      endSession();
      checks.stop();
      setStatus((current) => (current.state === "signed-in" ? { ...current, ended: true } : current));
    },
    [checks, clock, followSignOut],
  );
  /** For what does not depend on who is signed in: finding that out, and signing in. */
  const anyone = useMemo(() => createApiClient({ onSignedOut }), [onSignedOut]);

  // All tabs share one session. Another tab may have signed out, or signed someone else in.
  const check = useCallback(() => {
    // Before anything can be written that is newer than the sign-out.
    if (followSignOut() || settingUp.isOn()) {
      return;
    }
    const signal = checks.begin();
    const sentAt = performance.now();
    anyone.request<AccountAnswer>(accountPath, { signal }).then(
      (answer) => {
        if (signal.aborted || followSignOut()) {
          return;
        }
        const current = accountFrom(answer, sentAt);
        clock.worksSince(sentAt);
        seeSession(ownerOf(current));
        clearDrafts(ownerOf(current));
        setStatus((before) => {
          if (before.state !== "signed-in") {
            return before;
          }
          const { user } = before;
          const same =
            current.id === user.id &&
            current.role === user.role &&
            current.name === user.name &&
            current.email === user.email &&
            current.look?.id === user.look?.id &&
            JSON.stringify(current.theme) === JSON.stringify(user.theme);
          // How long a look lasts is known only roughly. If it goes on after its end, that is asked again.
          const lasts = (current.look?.endsAt ?? 0) > (user.look?.endsAt ?? 0);
          if (same && !lasts && !before.ended) {
            return before;
          }
          // Someone signed in again in another tab, so what failed is worth repeating here too.
          const renewals = before.renewals + (before.ended ? 1 : 0);
          const lookedAs = user.look !== undefined && current.look?.id !== user.look.id ? user.name : before.lookedAs;
          return { ...before, user: same && !lasts ? user : current, renewals, ended: false, lookedAs };
        });
      },
      () => {
        // An ended session was reported to the client. Anything else will show when it matters.
      },
    );
  }, [anyone, checks, clock, followSignOut, settingUp]);

  const tryAgain = useCallback(() => {
    setStatus({ state: "loading" });
    setAttempt((count) => count + 1);
  }, []);
  // Nobody stands beside a computer at the wall that started before the server.
  const { pathname } = useLocation();
  useRetry(status.state === "unknown" && matchPath("/dashboards/:id/screen", pathname) !== null, tryAgain);

  const user = status.state === "signed-in" ? status.user : undefined;
  const userId = user?.id;
  const api = useMemo(
    () => (userId === undefined ? anyone : createApiClient({ userId, onSignedOut, onOtherUser: check })),
    [anyone, userId, onSignedOut, check],
  );

  useEffect(() => {
    const signal = finding.begin();
    const options = { signal };
    if (noticeSignOut()) {
      forgetAhead(); // It can be about the session that ended.
    }
    const find = async (): Promise<Status> => {
      const sentAt = sentAhead(accountPath) ?? performance.now();
      try {
        const user = accountFrom(await anyone.request<AccountAnswer>(accountPath, options), sentAt);
        signal.throwIfAborted();
        if (noticeSignOut()) {
          return await find(); // The answer can be about the session that ended.
        }
        clock.worksSince(sentAt);
        seeSession(ownerOf(user));
        // Someone else may have signed in from another tab.
        clearDrafts(ownerOf(user));
        return { state: "signed-in", user, renewals: 0, ended: false };
      } catch (error) {
        signal.throwIfAborted();
        if (toApiError(error).code !== "sign_in_required") {
          throw error;
        }
      }
      const { needed, password_reset: passwordReset } = await anyone.request<SetupState>("/api/setup", options);
      return needed ? { state: "setup" } : { state: "signed-out", passwordReset };
    };
    const show = (found: Status) => {
      if (!signal.aborted) {
        setStatus(found);
      }
    };
    find().then(show, (error: unknown) => {
      // Being stopped is no mistake to report.
      if (!signal.aborted) {
        show({ state: "unknown", error: toApiError(error) });
      }
    });
    return finding.stop;
  }, [anyone, clock, finding, attempt]);

  const signIn = useCallback(
    (user: Account) => {
      // Now, because what is written from here on is newer than a sign-out of before. If the
      // page is still open behind the form, it is older and goes away too.
      if (noticeSignOut() && userId !== undefined) {
        flushSync(() => {
          setStatus({ state: "loading" });
        });
        void navigate("/", { replace: true });
      }
      endSession();
      seeSession(user.id);
      // Unsaved SQL can contain what another person should not see.
      clearDrafts(user.id);
      finding.stop();
      checks.stop();
      clock.worksSince(performance.now());
      setStatus((current) => ({
        state: "signed-in",
        user,
        renewals: current.state === "signed-in" ? current.renewals + 1 : 0,
        ended: false,
      }));
    },
    [checks, clock, finding, navigate, userId],
  );

  const signOut = useCallback(async () => {
    const askedAt = Date.now();
    try {
      await api.request("/api/session", { method: "DELETE" });
    } catch (error) {
      if (toApiError(error).code === "other_user") {
        return; // This tab shows them now.
      }
      throw error;
    }
    announceSignOut(askedAt);
    checks.stop();
    // At once, so that no page with unsaved changes can stop the navigation.
    flushSync(() => {
      setStatus({ state: "signed-out" });
    });
    // The next person starts at the beginning, not where this one was.
    await navigate("/", { replace: true });
  }, [api, checks, navigate]);

  /** Starts the page again after the server gave the session to somebody else to see, or back. */
  const startAgain = useCallback(
    (path: string) => {
      checks.stop();
      // At once, so that no page with unsaved changes can stop the navigation, and nothing of it stays.
      flushSync(() => {
        setStatus({ state: "loading" });
      });
      void navigate(path, { replace: true });
      setAttempt((count) => count + 1);
    },
    [checks, navigate],
  );
  const beginLook = useCallback(
    async (id: string) => {
      await api.request("/api/look", { method: "POST", body: { user_id: id } });
      startAgain("/");
    },
    [api, startAgain],
  );
  const endLook = useCallback(async () => {
    await anyone.request("/api/look", { method: "DELETE" });
    startAgain(userId === undefined || inDemo ? "/" : `/users/${userId}`);
  }, [anyone, startAgain, userId]);
  // The server ends it by itself. This tab then shows that, also if nobody touches it.
  const lookEndsAt = user?.look?.endsAt;
  useEffect(() => {
    if (lookEndsAt === undefined) {
      return;
    }
    const timer = window.setTimeout(check, Math.max(0, lookEndsAt - performance.now()) + 1000);
    return () => {
      window.clearTimeout(timer);
    };
  }, [lookEndsAt, check]);

  const userChanged = useCallback(
    ({ id, email, name, role, theme }: Account) => {
      if (id !== userId) {
        return;
      }
      // A check that still runs can have been answered before the change.
      checks.stop();
      setStatus((current) => {
        if (current.state !== "signed-in" || current.user.id !== id) {
          return current;
        }
        // The answer can be older than a check that found a lower role. Nobody can raise their own.
        const known = isLowerRole(current.user.role, role) ? current.user.role : role;
        return { ...current, user: { ...current.user, email, name, role: known, ...(theme && { theme }) } };
      });
    },
    [checks, userId],
  );

  // Before the page is painted. While nobody knows who is signed in, it has the colours of public/theme.js.
  const theme = user?.theme;
  const isNobody = status.state === "signed-out" || status.state === "setup";
  useLayoutEffect(() => {
    if (userId !== undefined || isNobody) {
      showColors(theme);
    }
  }, [userId, isNobody, theme]);

  const renewals = status.state === "signed-in" ? status.renewals : 0;
  const loading = status.state === "loading";
  useEffect(() => {
    if (loading) {
      return; // Finding out who is signed in notices a sign-out itself, and then starts again.
    }
    // Without a session there is no page to leave, but drafts can wait for their owner.
    const [follow, onFocus] = userId === undefined ? [noticeSignOut, noticeSignOut] : [followSignOut, check];
    if (userId === undefined) {
      noticeSignOut(); // One that came while this tab was loading.
    }
    const onStorage = ({ key }: StorageEvent) => {
      if (key === signOutKey) {
        follow();
      }
    };
    window.addEventListener("focus", onFocus);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("storage", onStorage);
    };
  }, [loading, userId, check, followSignOut]);

  const ended = status.state === "signed-in" && status.ended;
  const session = useMemo<Session | undefined>(
    () => user && { user, api, renewals, ended, signOut, beginLook, endLook, userChanged },
    [user, api, renewals, ended, signOut, beginLook, endLook, userChanged],
  );

  const setUp = async (values: object) => {
    const { signed_in: isSignedIn = true, ...first } = await anyone.request<Account & { signed_in?: boolean }>(
      "/api/setup",
      { method: "POST", body: values },
    );
    if (isSignedIn) {
      signIn(first);
    } else {
      setStatus({ state: "signed-out" }); // They need a second factor, which the sign-in sets up.
    }
  };

  switch (status.state) {
    case "loading":
      return (
        <main>
          <LoadingState>Opening Plotgres</LoadingState>
        </main>
      );
    case "unknown":
      return (
        <main>
          <ErrorState
            title="Plotgres cannot be opened"
            requestId={status.error.requestId}
            action={<Button onClick={tryAgain}>Try again</Button>}
          >
            {status.error.message}
          </ErrorState>
        </main>
      );
    case "setup":
      return (
        <SetupPage
          onSubmit={setUp}
          onAlreadyDone={() => {
            setStatus({ state: "signed-out" });
          }}
        />
      );
    case "signed-out":
      return <SignInPage api={anyone} known={status.passwordReset} onSignedIn={signIn} />;
    case "signed-in":
      return (
        <SessionContext value={session}>
          {/* Another user must not find what the previous one left on the screen, nor a message
              about it that arrives late. */}
          <div key={status.user.id} style={{ display: "contents" }}>
            <ToastProvider>{children}</ToastProvider>
          </div>
          <Dialog
            open={status.lookedAs !== undefined && !status.ended}
            title="You see Plotgres as yourself again"
            onClose={() => {
              setStatus({ ...status, lookedAs: undefined });
            }}
          >
            <p>
              The preview as {status.lookedAs} has ended. That happens after 15 minutes, when you end it in another tab,
              and when one of you signs out or gets another role.
            </p>
            <div>
              <Button
                variant="primary"
                onClick={() => {
                  setStatus({ ...status, lookedAs: undefined });
                }}
              >
                OK
              </Button>
            </div>
          </Dialog>
          <Dialog open={status.ended} title="Your session has ended" dismissible={false} onClose={() => undefined}>
            <p>Sign in again to continue. Nothing on this page was lost.</p>
            <SignInAgain
              api={anyone}
              email={status.user.look === undefined ? status.user.email : "" /* It is not theirs. */}
              onSignedIn={signIn}
              onSettingUp={settingUp.turn}
            />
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
        .catch((error: unknown) => {
          setErrors(toErrors(error));
        })
        .finally(() => {
          setPending(false);
        });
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

/** Whether a link for a new password can be sent. It asks the server unless that is `known`. */
function usePasswordReset(api: ApiClient, known?: boolean) {
  const [passwordReset, setPasswordReset] = useState(known);
  const loads = useLatest();
  useEffect(() => {
    if (known !== undefined) {
      return;
    }
    const signal = loads.begin();
    api.request<SetupState>("/api/setup", { signal }).then(
      (setup) => {
        if (!signal.aborted) {
          setPasswordReset(setup.password_reset);
        }
      },
      () => {
        // Then the page says to ask an administrator, which always works.
      },
    );
    return loads.stop;
  }, [api, known, loads]);
  return passwordReset;
}

/** `known` is missing for someone who just signed out. */
function SignInPage({
  api,
  known,
  onSignedIn,
}: {
  api: ApiClient;
  known: boolean | undefined;
  onSignedIn: (user: Account) => void;
}) {
  usePageTitle("Sign in");
  const { pathname, search, hash } = useLocation();
  const methods = useSignInMethods();
  const passwordReset = usePasswordReset(api, known);
  const signIn = usePasswordSignIn(api, onSignedIn);
  if (signIn.step.name !== "password") {
    return (
      <EntryLayout title={stepTitles[signIn.step.name]} focusTitle>
        <SecondFactorStep key={signIn.step.name} {...signIn} />
      </EntryLayout>
    );
  }
  return (
    <SignInScreen
      {...methods}
      returnTo={pathname + search + hash}
      passwordReset={passwordReset}
      pending={signIn.pending}
      errors={signIn.errors}
      onSubmit={signIn.submitPassword}
    />
  );
}

function SignInAgain({
  api,
  email,
  onSignedIn,
  onSettingUp,
}: {
  api: ApiClient;
  email: string;
  onSignedIn: (user: Account) => void;
  onSettingUp: (isSettingUp: boolean) => void;
}) {
  const signIn = usePasswordSignIn(api, onSignedIn);
  const isSettingUp = signIn.step.name === "setup" || signIn.step.name === "recovery";
  useEffect(() => {
    onSettingUp(isSettingUp);
    return () => {
      onSettingUp(false);
    };
  }, [isSettingUp, onSettingUp]);
  const passwordReset = usePasswordReset(api);
  // The form is there at once, because the dialog moves the focus to it.
  const { methods, retry } = useSignInMethods();
  const { password, providers } = methods ?? passwordOnly;
  if (signIn.step.name !== "password") {
    return <SecondFactorStep key={signIn.step.name} {...signIn} />;
  }
  return (
    <>
      {password && (
        <SignInForm
          email={email}
          passwordReset={passwordReset}
          pending={signIn.pending}
          errors={signIn.errors}
          onSubmit={signIn.submitPassword}
        />
      )}
      {/* In another tab, because leaving this one would lose what is not saved. */}
      <ProviderLinks providers={providers} returnTo="/" alternative={password} newTab />
      <ProvidersFailed retry={retry} />
    </>
  );
}
