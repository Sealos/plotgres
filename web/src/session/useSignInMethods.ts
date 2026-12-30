import { useEffect, useState } from "react";

import { createApiClient } from "../api/client";
import { isAborted } from "../api/errors";
import type { SignInMethods } from "../api/types";

/** For requests that do not depend on who is signed in. */
export const anyone = createApiClient({ onSignedOut: () => undefined });

interface LoadedMethods {
  /** Undefined until they are known. If they cannot be loaded, the form for a password is worth a try. */
  methods: SignInMethods | undefined;
  /** Only if they could not be loaded. What is shown stays meanwhile. */
  retry: (() => void) | undefined;
}

export function useSignInMethods(): LoadedMethods {
  const [methods, setMethods] = useState<SignInMethods>();
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    anyone.request<SignInMethods>("/api/sign-in", { signal }).then(
      (loaded) => {
        if (!signal.aborted) {
          setMethods(loaded);
          setFailed(false);
        }
      },
      (error: unknown) => {
        if (!isAborted(error, signal)) {
          setMethods((known) => known ?? { password: true, providers: [] });
          setFailed(true);
        }
      },
    );
    return () => {
      controller.abort();
    };
  }, [attempt]);
  return {
    methods,
    retry: failed
      ? () => {
          setAttempt(attempt + 1);
        }
      : undefined,
  };
}
