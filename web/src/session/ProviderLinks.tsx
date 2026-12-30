import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { SignInProvider } from "../api/types";
import { Button, Icon } from "../ui";
import { goTo, rememberStart } from "./goTo";
import styles from "./ProviderLinks.module.css";
import { anyone } from "./useSignInMethods";

interface ProviderLinksProps {
  providers: readonly SignInProvider[];
  /** The page to show after signing in. */
  returnTo: string;
  /** Whether there is a form for a password above. */
  alternative: boolean;
  newTab?: boolean;
}

const startOf = (id: string, returnTo: string) =>
  `/sign-in/${encodeURIComponent(id)}?${new URLSearchParams({ return_to: returnTo }).toString()}`;

/**
 * One button for each identity provider. Google and Microsoft have rules for theirs: the
 * words, the logo in its own colours, the same size for all, and these colours. Only a
 * click starts a sign-in, because it ends the present session of the browser.
 */
export function ProviderLinks({ providers, returnTo, alternative, newTab = false }: ProviderLinksProps) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  if (providers.length === 0) {
    return null;
  }

  async function start(id: string) {
    setPending(true);
    setError(undefined);
    try {
      const { url } = await anyone.request<{ url: string }>(`/api/sign-in/${encodeURIComponent(id)}`, {
        method: "POST",
        body: { return_to: returnTo },
      });
      rememberStart(startOf(id, returnTo));
      goTo(url);
    } catch (failure) {
      setError(describeError(failure));
    }
    // Also when it worked: Back can show this page again as it was left.
    setPending(false);
  }

  return (
    <div className={styles.providers}>
      {alternative && <p className={styles.or}>or</p>}
      {providers.map(({ id, name }) => {
        const content = (
          <>
            <ProviderLogo id={id} />
            Sign in with {name}
          </>
        );
        return newTab ? (
          <Link key={id} to={startOf(id, returnTo)} target="_blank" className={styles.provider}>
            {content}
          </Link>
        ) : (
          <button
            key={id}
            type="button"
            className={styles.provider}
            disabled={pending}
            onClick={() => {
              void start(id);
            }}
          >
            {content}
          </button>
        );
      })}
      {error !== undefined && (
        <p role="alert" className={styles.error}>
          {error}
        </p>
      )}
      {newTab && <p className={styles.hint}>A provider opens in a new tab. Come back to this one afterwards.</p>}
    </div>
  );
}

/** In place of the providers. Someone who has no password would not know what to do. */
export function ProvidersFailed({ retry }: { retry: (() => void) | undefined }) {
  return (
    retry !== undefined && (
      <div role="alert" className={styles.providers}>
        <p>Other ways to sign in could not be loaded.</p>
        <div>
          <Button onClick={retry}>Try again</Button>
        </div>
      </div>
    )
  );
}

function ProviderLogo({ id }: { id: string }) {
  switch (id) {
    case "google":
      return (
        <svg aria-hidden="true" width="20" height="20" viewBox="0 0 48 48">
          <path
            fill="#EA4335"
            d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
          />
          <path
            fill="#4285F4"
            d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
          />
          <path
            fill="#FBBC05"
            d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
          />
          <path
            fill="#34A853"
            d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
          />
        </svg>
      );
    case "microsoft":
      return (
        <svg aria-hidden="true" width="21" height="21" viewBox="0 0 21 21">
          <path fill="#f25022" d="M1 1h9v9H1z" />
          <path fill="#00a4ef" d="M1 11h9v9H1z" />
          <path fill="#7fba00" d="M11 1h9v9h-9z" />
          <path fill="#ffb900" d="M11 11h9v9h-9z" />
        </svg>
      );
    default:
      return <Icon name="key" />;
  }
}
