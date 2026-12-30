import { useState } from "react";

import { describeError } from "../api/failures";
import { exactTime } from "../app/time";
import { TimeAgo } from "../app/TimeAgo";
import { accessNames } from "../connections/access";
import { useSession } from "../session/session";
import { roleNames } from "../shell/navigation";
import { Badge, Button, ConfirmDialog, ListTable, useToast } from "../ui";
import styles from "./tokens.module.css";
import { scopeName, type Token, willPause } from "./types";

interface TokenTableProps {
  label: string;
  tokens: readonly Token[];
  /** Where they are, without the identifier. */
  path: string;
  /** Whether tokens are allowed at all. If not, none of them works. */
  enabled: boolean;
  /** Whether each one says whose it is. */
  isWhole?: boolean;
  onRevoked: () => void;
}

const describeOwner = ({ user, role, created_by }: Token) =>
  user !== null
    ? `Of ${user.name}`
    : `Service token, ${role === null ? "" : roleNames[role].toLowerCase()}, created by ${created_by?.name ?? "someone who is gone"}`;

const stateOf = ({ expired, paused, stopped }: Token, enabled: boolean) => {
  if (expired) {
    return <Badge tone="warning">Expired</Badge>;
  }
  if (!enabled) {
    return <Badge>Turned off</Badge>;
  }
  if (stopped) {
    return <Badge tone="warning">Host not allowed</Badge>;
  }
  return paused && <Badge tone="warning">Paused</Badge>;
};

/** Access tokens, and what can be done about them. */
export function TokenTable({ label, tokens, path, enabled, isWhole = false, onRevoked }: TokenTableProps) {
  const [asked, setAsked] = useState<Token>();
  return (
    <>
      <ListTable
        label={label}
        items={tokens}
        keyOf={({ id }) => id}
        columns={[
          {
            header: "Token",
            cell: (token) => (
              <>
                {token.name} {stateOf(token, enabled)}
                {isWhole && <span className={styles.detail}>{describeOwner(token)}</span>}
                {token.application !== null && (
                  <span className={styles.detail}>
                    Application of {token.application}, connected {exactTime(token.created_at)}
                  </span>
                )}
                <span className={styles.detail}>{token.scopes.map(scopeName).join(", ")}</span>
                {token.grants.length > 0 && (
                  <span className={styles.detail}>
                    {token.grants
                      .map(({ connection, access }) => `${connection.name}: ${accessNames[access]}`)
                      .join(", ")}
                  </span>
                )}
                <span className={styles.detail}>
                  {token.expired ? "Expired" : "Expires"} {exactTime(token.expires_at)}
                </span>
                {isWhole && token.pauses_at !== null && willPause(token) && (
                  <span className={styles.detail}>
                    {token.paused ? "Paused since" : "Pauses"} {exactTime(token.pauses_at)}, until {token.user?.name}{" "}
                    signs in again{token.has_groups && " through their provider"}
                  </span>
                )}
              </>
            ),
          },
          {
            header: "Last used",
            cell: ({ last_used_at: time }) => (time === null ? "Never" : <TimeAgo time={time} />),
          },
          {
            header: "Actions",
            headerHidden: true,
            cell: (token) => (
              <Button
                onClick={() => {
                  setAsked(token);
                }}
                aria-label={`Revoke the token ${token.name}`}
              >
                Revoke
              </Button>
            ),
          },
        ]}
      />
      <RevokeDialog
        token={asked}
        path={path}
        onClose={() => {
          setAsked(undefined);
        }}
        onRevoked={onRevoked}
      />
    </>
  );
}

function RevokeDialog({
  token,
  path,
  onClose,
  onRevoked,
}: {
  token: Token | undefined;
  path: string;
  onClose: () => void;
  onRevoked: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const close = () => {
    setError(undefined);
    onClose();
  };
  async function revoke({ id, name }: Token) {
    setPending(true);
    try {
      await api.request(`${path}/${id}`, { method: "DELETE" });
      close();
      toast("success", `The token ${name} does not work any more.`);
      onRevoked();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }
  return (
    <ConfirmDialog
      open={token !== undefined}
      danger
      title={`Revoke ${token?.name ?? "this token"}?`}
      confirmLabel="Revoke token"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        if (token !== undefined) {
          void revoke(token);
        }
      }}
    >
      It stops working at once, and so does what it runs now. This cannot be undone.{" "}
      {token?.application != null
        ? "To use the application again, connect it again."
        : "Programs that use it need a new one."}
    </ConfirmDialog>
  );
}
