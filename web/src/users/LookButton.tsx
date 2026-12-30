import { useState } from "react";

import { describeError } from "../api/failures";
import type { UserAccount } from "../api/types";
import { useSession } from "../session/session";
import { Button, ConfirmDialog } from "../ui";

/** Shows an administrator what somebody else sees. */
export function LookButton({ user: { id, name } }: { user: UserAccount }) {
  const { beginLook } = useSession();
  const [asking, setAsking] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const begin = () => {
    setPending(true);
    setError(undefined);
    beginLook(id).catch((failure: unknown) => {
      setError(describeError(failure));
      setPending(false);
    });
  };
  return (
    <>
      <Button
        icon="user"
        onClick={() => {
          setError(undefined);
          setAsking(true);
        }}
      >
        See as this user
      </Button>
      <ConfirmDialog
        open={asking}
        title={`See Plotgres as ${name}?`}
        confirmLabel="Start looking"
        pending={pending}
        error={error}
        onCancel={() => {
          setAsking(false);
        }}
        onConfirm={begin}
      >
        <p>
          You see the library, dashboards and questions as {name} does, with the rows that row-level security shows to
          them. What is private to them is not shown.
        </p>
        <p>
          You can only look, in all tabs of this browser. It ends after 15 minutes, or when you stop it. The audit log
          says that you did this.
        </p>
      </ConfirmDialog>
    </>
  );
}
