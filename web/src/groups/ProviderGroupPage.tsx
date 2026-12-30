import { useState } from "react";
import { Link, useParams } from "react-router";

import { describeError } from "../api/failures";
import type { ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { usePageNavigate } from "../app/late";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { accessNames } from "../connections/access";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { roleNames } from "../shell/navigation";
import { Button, ConfirmDialog, EmptyState, ListTable, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { GroupDialog } from "./GroupDialog";
import { type GroupMapping, type GroupPerson, groupsPath, type GroupSettings } from "./groups";
import { groupList } from "./PeopleGroupPage";
import { PeopleTable, RoleNote } from "./PeopleTable";

type Details = GroupMapping & { people: readonly GroupPerson[] };

/** A group at a sign-in provider: who was in it at their last sign-in, and what they get. */
export function ProviderGroupPage() {
  const { user } = useSession();
  const { id = "" } = useParams();
  return user.role === "administrator" ? <Group key={id} id={id} /> : <NotFoundPage />;
}

function Group({ id }: { id: string }) {
  const group = useResource<Details>(`${groupsPath}/${id}`);
  const settings = useResource<GroupSettings>(groupsPath);
  usePageTitle(group.data?.group ?? "Group");
  return (
    <ResourceView resource={group} loading="Loading the group" failed="The group could not be loaded" back={groupList}>
      {(details) => (
        <ResourceView
          resource={settings}
          loading="Loading the group"
          failed="The settings for groups could not be loaded"
        >
          {(answer) => <Content group={details} settings={answer} onChanged={group.reload} />}
        </ResourceView>
      )}
    </ResourceView>
  );
}

function Content({ group, settings, onChanged }: { group: Details; settings: GroupSettings; onChanged: () => void }) {
  const [open, setOpen] = useState<"change" | "remove">();
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const provider = settings.providers.find(({ id }) => id === group.provider);
  const name = provider?.name ?? group.provider;
  const close = () => {
    setOpen(undefined);
  };
  return (
    <>
      <PageHeader
        title={group.group}
        description={
          provider === undefined ? `A group at ${name}, whose groups are not read any more` : `A group at ${name}`
        }
        actions={
          <>
            <Button
              onClick={() => {
                setOpen("change");
              }}
            >
              Change what it gives
            </Button>
            {!group.role_from_environment && (
              <Button
                variant="danger"
                onClick={() => {
                  setOpen("remove");
                }}
              >
                Remove
              </Button>
            )}
          </>
        }
      />
      <PageSection
        title="People"
        description={`${name} decides who is in this group, so it cannot be changed here. These people were in it at their last sign-in there.`}
      >
        {group.people.length === 0 ? (
          <EmptyState title="Nobody yet">
            People appear here once they signed in through {name}. Whoever is in the group there and has not signed in
            since is not known here.
          </EmptyState>
        ) : (
          <PeopleTable people={group.people} />
        )}
        <p>
          Any other sign-in, such as with a password, ends what the group gave, except for a lower role. For people who
          should have access whatever the provider says, <Link to={groupList.to}>create a group here</Link>.
        </p>
      </PageSection>
      <PageSection
        title="What it gives"
        description="A change applies at once to the people above, and to others when they sign in."
      >
        {group.role !== null && (
          <p>
            The role <strong>{roleNames[group.role]}</strong>
            {group.role_from_environment
              ? ", which an environment variable of the server sets. It cannot be changed or removed here."
              : "."}
          </p>
        )}
        {group.access.length === 0 ? (
          <p>No access to connections.</p>
        ) : (
          <ListTable
            label="What this group gives"
            items={group.access}
            keyOf={({ connection_id: id }) => id}
            columns={[
              {
                header: "Connection",
                cell: ({ connection_id: id, name: connection }) => (
                  <Link to={`/connections/${id}/access`}>{connection}</Link>
                ),
              },
              { header: "Access", cell: ({ access }) => accessNames[access] },
            ]}
          />
        )}
        <RoleNote people={group.people} />
      </PageSection>
      <GroupDialog
        open={open === "change"}
        mapping={group}
        providers={settings.providers}
        connections={connections}
        onClose={close}
        onSaved={() => {
          close();
          onChanged();
        }}
      />
      <RemoveDialog open={open === "remove"} group={group} onClose={close} />
    </>
  );
}

function RemoveDialog({ open, group, onClose }: { open: boolean; group: Details; onClose: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  async function remove() {
    setPending(true);
    try {
      await api.request(`${groupsPath}/${group.id}`, { method: "DELETE" });
      toast("success", `“${group.group}” gives nothing any more.`);
      await navigate(groupList.to);
    } catch (failure) {
      setError(describeError(failure));
      setPending(false);
    }
  }

  return (
    <ConfirmDialog
      open={open}
      danger
      title={`Remove “${group.group}”?`}
      confirmLabel="Remove"
      pending={pending}
      error={error}
      onCancel={() => {
        setError(undefined);
        onClose();
      }}
      onConfirm={() => {
        void remove();
      }}
    >
      <p>
        People lose at once what only this group gives them, and what they run with it stops. What you gave them by hand
        stays. Someone whose account exists only because of a group is deactivated. The group at the provider stays.
      </p>
    </ConfirmDialog>
  );
}
