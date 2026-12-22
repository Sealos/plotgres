import { useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import type { Identity, UserAccount } from "../api/types";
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
  const nameOf = (identity: Identity) => identity.provider ?? identity.issuer;

  async function remove(identity: Identity) {
    setPending(true);
    try {
      await api.request(`/api/users/${id}/identities/${identity.id}`, { method: "DELETE" });
      toast("success", `${nameOf(identity)} was disconnected from ${name}.`);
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
      {({ identities: items }) => (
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
                void remove(asking);
              }
            }}
          >
            <p>
              They are signed out everywhere. If the provider confirms their email, they are connected again when they next sign
              in there. To keep them out, deactivate them.
            </p>
          </ConfirmDialog>
        </>
      )}
    </ResourceView>
  );
}
