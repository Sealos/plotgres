import { useEffect, useState } from "react";

import { createApiClient } from "../api/client";
import { isAborted } from "../api/errors";
import type { SignInMethods } from "../api/types";

/** For requests that do not depend on who is signed in. */
export const anyone = createApiClient({ onSignedOut: () => undefined });

/** Undefined until they are known. If they cannot be loaded, the form for a password is worth a try. */
export function useSignInMethods(): SignInMethods | undefined {
  const [methods, setMethods] = useState<SignInMethods>();
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    anyone.request<SignInMethods>("/api/sign-in", { signal }).then(
      (loaded) => { if (!signal.aborted) { setMethods(loaded); } },
      (error: unknown) => { if (!isAborted(error, signal)) { setMethods({ password: true, providers: [] }); } },
    );
    return () => { controller.abort(); };
  }, []);
  return methods;
}
