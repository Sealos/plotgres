import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";

import type { ApiError } from "../api/errors";
import { toApiError } from "../api/failures";
import { LinkButton } from "../app/LinkButton";
import { EntryLayout } from "../screens/EntryLayout";
import { LoadingState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { startedAt } from "./goTo";
import { ProviderLinks, ProvidersFailed } from "./ProviderLinks";
import { forgetSamlAnswer, samlAnswer } from "./samlAnswer";
import { anyone, useSignInMethods } from "./useSignInMethods";

/** Runs something once, also where React runs effects twice, because an answer of a provider works once. */
function useOnce(run: () => Promise<void>): ApiError | undefined {
  const [error, setError] = useState<ApiError>();
  const started = useRef(false);
  useEffect(() => {
    if (!started.current) {
      started.current = true;
      run().catch((failure: unknown) => {
        setError(toApiError(failure));
      });
    }
  }, [run]);
  return error;
}

/**
 * Where a sign-in through one provider starts, for whoever has the address of it. It waits
 * for a click: another site can open this page, but not sign anyone in.
 */
export function ProviderStartPage() {
  usePageTitle("Sign in");
  const { provider = "" } = useParams();
  const [search] = useSearchParams();
  const { methods, retry } = useSignInMethods();
  if (methods === undefined) {
    return (
      <main>
        <LoadingState>Loading the provider</LoadingState>
      </main>
    );
  }
  const found = methods.providers.filter(({ id }) => id === provider);
  return (
    <EntryLayout
      title="Sign in"
      description={found.length === 0 && retry === undefined ? "This provider is not set up here." : undefined}
    >
      <ProviderLinks providers={found} returnTo={search.get("return_to") ?? "/"} alternative={false} />
      <ProvidersFailed retry={retry} />
      <p style={{ marginTop: "var(--space-4)" }}>
        <LinkButton to="/" variant="quiet">
          Open Plotgres
        </LinkButton>
      </p>
    </EntryLayout>
  );
}

/** Where a provider sends people back to. */
export function ProviderCallbackPage() {
  usePageTitle("Sign in");
  const { provider = "" } = useParams();
  const [search] = useSearchParams();
  const navigate = useNavigate();
  const [answer] = useState<Record<string, string>>(() =>
    provider === "saml"
      ? samlAnswer()
      : Object.fromEntries(["code", "state", "iss", "error"].map((name) => [name, search.get(name) ?? ""])),
  );
  const error = useOnce(
    useCallback(async () => {
      // The code must not stay in the history of the browser, nor the answer in its storage.
      window.history.replaceState(window.history.state, "", window.location.pathname);
      forgetSamlAnswer();
      const { return_to: returnTo } = await anyone.request<{ return_to: string }>(
        `/api/sign-in/${encodeURIComponent(provider)}/complete`,
        {
          method: "POST",
          body: answer,
        },
      );
      await navigate(returnTo, { replace: true });
    }, [answer, navigate, provider]),
  );
  return error === undefined ? (
    <main>
      <LoadingState visible>Signing you in</LoadingState>
    </main>
  ) : (
    <Failure error={error}>
      <LinkButton to={startedAt() ?? `/sign-in/${encodeURIComponent(provider)}`} variant="primary" reloadDocument>
        Try again
      </LinkButton>{" "}
      <LinkButton to="/">Open Plotgres</LinkButton>
    </Failure>
  );
}

function Failure({ error, children }: { error: ApiError; children: ReactNode }) {
  return (
    <EntryLayout title="That did not work" focusTitle description={error.message}>
      {error.requestId !== undefined && <p>Request {error.requestId}</p>}
      <p style={{ marginTop: "var(--space-4)" }}>{children}</p>
    </EntryLayout>
  );
}
