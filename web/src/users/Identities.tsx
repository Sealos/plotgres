import { useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import type { Identity, UserAccount } from "../api/types";
import { identityName } from "../account/identityName";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { useSession } from "../session/session";
import { Button, ConfirmDialog, ListTable, useToast } from "../ui";

interface IdentitiesProps {
  user: UserAccount;
  onRemoved: () => void;
  onRefused: (error: ApiError) => void;
}

/** The identity providers that open the account of a user. */
export function Identities({ user: { id, name }, onRemoved, onRefused }: IdentitiesProps) {
  const { api } = useSession();
  const toast = useToast();
  const identities = useResource<{ identities: readonly Identity[] }>(`/api/users/${id}/identities`);
  const [asking, setAsking] = useState<Identity>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function remove(identity: Identity, provider: string) {
    setPending(true);
    try {
      await api.request(`/api/users/${id}/identities/${identity.id}`, { method: "DELETE" });
      toast("success", `${provider} was disconnected from ${name}.`);
      setAsking(undefined);
      identities.reload();
      onRemoved();
    } catch (failure) {
      setError(describeError(failure));
      onRefused(toApiError(failure));
    }
    setPending(false);
  }

  return (
    <ResourceView resource={identities} loading="Loading the providers" failed="The providers could not be loaded">
      {({ identities: items }) => {
        const nameOf = (identity: Identity) => identityName(identity, items);
        return (
        <>
          <ListTable
            label="Connected providers"
            items={items}
            keyOf={(identity) => identity.id}
            columns={[
              { header: "Provider", cell: nameOf },
              { header: "Last used", cell: ({ last_used_at: time }) => (time === null ? "Never" : <TimeAgo time={time} />) },
              {
                header: "Disconnect",
                cell: (identity) => (
                  <Button
                    variant="quiet"
                    aria-label={`Disconnect ${nameOf(identity)}`}
                    onClick={() => {
                      setError(undefined);
                      setAsking(identity);
                    }}
                  >
                    Disconnect
                  </Button>
                ),
              },
            ]}
          />
          <ConfirmDialog
            open={asking !== undefined}
            danger
            title={`Disconnect ${asking === undefined ? "" : nameOf(asking)} from ${name}?`}
            confirmLabel="Disconnect"
            pending={pending}
            error={error}
            onCancel={() => { setAsking(undefined); }}
            onConfirm={() => {
              if (asking !== undefined) {
                void remove(asking, nameOf(asking));
              }
            }}
          >
            <p>
              They are signed out everywhere. Their email alone does not connect them again: they do it in their account, after
              signing in with their password, or you allow it here afterwards.
            </p>
          </ConfirmDialog>
        </>
        );
      }}
    </ResourceView>
  );
}
