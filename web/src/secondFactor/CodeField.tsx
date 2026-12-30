import { useState } from "react";

import { Button, TextField } from "../ui";

/** A code of the app, or in its place a recovery code. Both have the name `code`. */
export function CodeField({ autoFocus = false }: { autoFocus?: boolean }) {
  const [isRecovery, setRecovery] = useState(false);
  return (
    <>
      {isRecovery ? (
        <TextField
          key="recovery"
          name="code"
          label="Recovery code"
          code
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          hint="One of those that you stored when you set up the app. Each works once."
          data-autofocus={autoFocus || undefined}
        />
      ) : (
        <TextField
          key="app"
          name="code"
          label="Code from your authenticator app"
          code
          inputMode="numeric"
          autoComplete="one-time-code"
          hint="Six digits, which change every 30 seconds."
          data-autofocus={autoFocus || undefined}
        />
      )}
      <div>
        <Button
          variant="quiet"
          onClick={() => {
            setRecovery(!isRecovery);
          }}
        >
          {isRecovery ? "Use the app" : "Use a recovery code"}
        </Button>
      </div>
    </>
  );
}
