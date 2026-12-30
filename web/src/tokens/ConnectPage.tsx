import { useEffect, useState } from "react";
import { useLoaderData, useNavigate } from "react-router";

import type { ApiError } from "../api/errors";
import { toApiError, toFormErrors } from "../api/failures";
import { LinkButton } from "../app/LinkButton";
import { EntryLayout } from "../screens/EntryLayout";
import { OwnProof, proofErrorFields, proofOf } from "../secondFactor/OwnProof";
import { goTo } from "../session/goTo";
import { useSession } from "../session/session";
import { Button, Form, type FormErrors, FormFields, LoadingState, Select, textOf } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { chosenScopes, ScopeFields, validateToken } from "./NewToken";
import { forgetRequest } from "./request";
import styles from "./tokens.module.css";
import { type AskedAccess, endsWithin, throughProvider, usualEnd } from "./types";

const title = "Connect an application";

/** Where an application sends people, to let it use the MCP server for them. Nothing happens without a click. */
export function ConnectPage() {
  usePageTitle(title);
  const query = useLoaderData<string>();
  const { api, renewals } = useSession();
  const [asked, setAsked] = useState<AskedAccess>();
  const [failure, setFailure] = useState<ApiError>();
  const [leaving, setLeaving] = useState(false);

  useEffect(() => {
    if (query === "") {
      return;
    }
    const controller = new AbortController();
    api.request<AskedAccess>("/api/oauth/check", { method: "POST", body: { query }, signal: controller.signal }).then(
      (found) => {
        setAsked(found);
        setFailure(undefined);
      },
      (error: unknown) => {
        if (!controller.signal.aborted) {
          setFailure(toApiError(error));
        }
      },
    );
    return () => {
      controller.abort();
    };
  }, [api, query, renewals]);

  const leave = (url: string) => {
    forgetRequest();
    setLeaving(true);
    goTo(url);
  };
  if (query === "") {
    return (
      <EntryLayout
        title={title}
        description="There is no request to answer here. Start in the application that you want to connect."
      >
        <p>
          <LinkButton to="/">Open Plotgres</LinkButton>
        </p>
      </EntryLayout>
    );
  }
  if (failure !== undefined) {
    return (
      <EntryLayout title="This application cannot be connected" focusTitle description={failure.message}>
        {failure.requestId !== undefined && <p>Request {failure.requestId}</p>}
        <p>
          <LinkButton to="/">Open Plotgres</LinkButton>
        </p>
      </EntryLayout>
    );
  }
  if (asked === undefined) {
    return (
      <main>
        <LoadingState visible>Finding out what this application is</LoadingState>
      </main>
    );
  }
  if (leaving) {
    return (
      <EntryLayout
        title={`Going back to ${asked.name}`}
        focusTitle
        description={
          asked.on_computer
            ? "If nothing happens, look at the application. You can close this page."
            : "If nothing happens, start again in the application."
        }
      >
        <p>
          <LinkButton to="/">Open Plotgres</LinkButton>
        </p>
      </EntryLayout>
    );
  }
  if (asked.problem !== null) {
    return (
      <EntryLayout
        title="This application cannot be connected"
        focusTitle
        description={
          <>
            <strong>{asked.name}</strong> of {asked.host} asks in a way that does not work here.
          </>
        }
      >
        <p>For whoever makes it: {asked.problem}</p>
        <p>
          <Button
            onClick={() => {
              leave(asked.decline_url);
            }}
          >
            Back to the application
          </Button>
        </p>
      </EntryLayout>
    );
  }
  if (asked.paused) {
    return <SignInAgain asked={asked} query={query} onDone={leave} />;
  }
  return <Consent asked={asked} query={query} onDone={leave} />;
}

interface AnswerProps {
  asked: AskedAccess;
  query: string;
  onDone: (url: string) => void;
}

/** For someone whose tokens are paused although their session goes on. What they allow would not work. */
function SignInAgain({ asked, query, onDone }: AnswerProps) {
  const { signOut } = useSession();
  const navigate = useNavigate();
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<ApiError>();

  async function leaveSession() {
    setPending(true);
    try {
      await signOut();
      // Signing out leads to the start. The sign-in is here instead, and then the question comes again.
      await navigate(`/connect?${query}`, { replace: true });
    } catch (error) {
      setFailure(toApiError(error));
      setPending(false);
    }
  }

  return (
    <EntryLayout
      title="Sign in again first"
      focusTitle
      description={
        <>
          <strong>{asked.name}</strong> of <strong>{asked.host}</strong> wants to use Plotgres for you. But you have not
          signed in for a while, so it could not use what you allow.
        </>
      }
    >
      <p>
        Sign out and sign in again. Then you can connect it here.
        {asked.has_groups && asked.needs_password && ` ${throughProvider}`}
      </p>
      {failure !== undefined && <p role="alert">You are still signed in. {failure.message}</p>}
      <div className={styles.answers}>
        <Button
          variant="primary"
          pending={pending}
          onClick={() => {
            void leaveSession();
          }}
        >
          Sign out
        </Button>
        <Button
          disabled={pending}
          onClick={() => {
            onDone(asked.decline_url);
          }}
        >
          Do not connect
        </Button>
      </div>
    </EntryLayout>
  );
}

function Consent({ asked, query, onDone }: AnswerProps) {
  const { api, user } = useSession();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();

  async function agree(values: FormData) {
    setPending(true);
    try {
      const { url } = await api.request<{ url: string }>("/api/oauth/agree", {
        method: "POST",
        body: {
          query,
          scopes: chosenScopes(values),
          expires_in_days: Number(textOf(values, "expires")),
          ...proofOf(values),
        },
      });
      onDone(url);
    } catch (error) {
      setErrors(
        toFormErrors(error, { invalid_scopes: "scopes", invalid_expires_in_days: "expires", ...proofErrorFields }),
      );
      setPending(false);
    }
  }

  return (
    <EntryLayout
      title={title}
      description={
        <>
          <strong>{asked.name}</strong> of <strong>{asked.host}</strong> wants to use Plotgres for you, {user.name} (
          {user.email}).
        </>
      }
    >
      <Form
        pending={pending}
        errors={errors}
        validate={validateToken}
        onSubmit={(values) => {
          void agree(values);
        }}
      >
        <p>
          {asked.on_computer ? (
            <>
              <strong>Go on only if you just started this in {asked.name}.</strong> The answer goes to a program on your
              computer, and Plotgres cannot tell which one it is.
            </>
          ) : (
            <>Go on only if you just started this there. Your browser then goes back to {asked.host}.</>
          )}
        </p>
        <p>
          It gets what you choose here, with your access at that time, and never more than you. What it reads leaves
          Plotgres and goes to the company behind it.
        </p>
        <FormFields saving={pending}>
          <ScopeFields role={user.role} offered={asked.scopes} />
          <Select
            name="expires"
            label="It ends"
            defaultValue={usualEnd(asked.max_days)}
            options={endsWithin(asked.max_days)}
          />
          {asked.needs_password && <OwnProof needsCode={asked.needs_code === true} />}
        </FormFields>
        <div className={styles.answers}>
          <Button type="submit" variant="primary" pending={pending}>
            Connect
          </Button>
          <Button
            disabled={pending}
            onClick={() => {
              onDone(asked.decline_url);
            }}
          >
            Do not connect
          </Button>
        </div>
        <p className={styles.muted}>You can end it at any time in your account, under Access tokens.</p>
      </Form>
    </EntryLayout>
  );
}
