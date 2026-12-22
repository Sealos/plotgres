import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";

import type { ApiError } from "../api/errors";
import { toApiError } from "../api/failures";
import { LinkButton } from "../app/LinkButton";
import { EntryLayout } from "../screens/EntryLayout";
import { LoadingState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { goTo, rememberStart, startedAt } from "./goTo";
import { anyone } from "./useSignInMethods";

/** Runs something once, also where React runs effects twice, because an answer of a provider works once. */
function useOnce(run: () => Promise<void>): ApiError | undefined {
  const [error, setError] = useState<ApiError>();
  const started = useRef(false);
  useEffect(() => {
    if (!started.current) {
      started.current = true;
      run().catch((failure: unknown) => { setError(toApiError(failure)); });
    }
  }, [run]);
  return error;
}

/** Asks the server for the address of a provider, and goes there. */
export function ProviderStartPage() {
  usePageTitle("Sign in");
  const { provider = "" } = useParams();
  const [search] = useSearchParams();
  const returnTo = search.get("return_to") ?? "/";
  const error = useOnce(useCallback(async () => {
    const { url } = await anyone.request<{ url: string }>(`/api/sign-in/${encodeURIComponent(provider)}`, {
      method: "POST",
      body: { return_to: returnTo },
    });
    rememberStart(`/sign-in/${encodeURIComponent(provider)}?${new URLSearchParams({ return_to: returnTo }).toString()}`);
    goTo(url);
  }, [provider, returnTo]));
  return error === undefined ? (
    <main><LoadingState>Going to the provider</LoadingState></main>
  ) : (
    <Failure error={error}><LinkButton to="/">Go to the sign-in</LinkButton></Failure>
  );
}

/** Where a provider sends people back to. */
export function ProviderCallbackPage() {
  usePageTitle("Sign in");
  const { provider = "" } = useParams();
  const [search] = useSearchParams();
  const navigate = useNavigate();
  const [answer] = useState(() => Object.fromEntries(["code", "state", "iss", "error"].map((name) => [name, search.get(name) ?? ""])));
  const error = useOnce(useCallback(async () => {
    // The code must not stay in the history of the browser.
    window.history.replaceState(window.history.state, "", window.location.pathname);
    const { return_to: returnTo } = await anyone.request<{ return_to: string }>(`/api/sign-in/${encodeURIComponent(provider)}/complete`, {
      method: "POST",
      body: answer,
    });
    await navigate(returnTo, { replace: true });
  }, [answer, navigate, provider]));
  return error === undefined ? (
    <main><LoadingState>Signing you in</LoadingState></main>
  ) : (
    <Failure error={error}>
      <LinkButton to={startedAt() ?? `/sign-in/${encodeURIComponent(provider)}`} variant="primary" reloadDocument>Try again</LinkButton>{" "}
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
