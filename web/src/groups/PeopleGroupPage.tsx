import { useState } from "react";
import { Link, useParams } from "react-router";

import { describeError } from "../api/failures";
import type { AccessLevel, ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { usePageNavigate } from "../app/late";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { useRowChange } from "../app/useRowChange";
import { accessNames, givenLevels } from "../connections/access";
import { LevelField } from "../connections/LevelField";
import { useGrantChange } from "../connections/useGrantChange";
import { FilesNote } from "../files/FromFiles";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, ConfirmDialog, EmptyState, ListTable, Select, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AddPeopleDialog } from "./AddPeopleDialog";
import { countPeople, type GroupPerson, type PeopleGroup, peopleGroupsPath } from "./groups";
import styles from "./groups.module.css";
import { NameDialog } from "./NameDialog";
import { PeopleTable, RoleNote } from "./PeopleTable";

type Details = PeopleGroup & { people: readonly GroupPerson[] };

/** The list of the groups. */
export const groupList = { to: "/users/groups", label: "Go to the groups" };

/** A group that was made here: who is in it, and what they get. */
export function PeopleGroupPage() {
  const { user } = useSession();
  const { id = "" } = useParams();
  return user.role === "administrator" ? <Group key={id} id={id} /> : <NotFoundPage />;
}

function Group({ id }: { id: string }) {
  const group = useResource<Details>(`${peopleGroupsPath}/${id}`);
  usePageTitle(group.data?.name ?? "Group");
  return (
    <ResourceView resource={group} loading="Loading the group" failed="The group could not be loaded" back={groupList}>
      {(details) => <Content group={details} onChanged={group.reload} />}
    </ResourceView>
  );
}

function Content({ group, onChanged }: { group: Details; onChanged: () => void }) {
  const [open, setOpen] = useState<"rename" | "delete">();
  const close = () => {
    setOpen(undefined);
  };
  return (
    <>
      <PageHeader
        title={group.name}
        description={`A group created here, with ${countPeople(group.members)}`}
        actions={
          <>
            <Button
              onClick={() => {
                setOpen("rename");
              }}
            >
              Rename
            </Button>
            <Button
              variant="danger"
              onClick={() => {
                setOpen("delete");
              }}
            >
              Delete
            </Button>
          </>
        }
      />
      <FilesNote kind="group" id={group.id} />
      <People group={group} onChanged={onChanged} />
      <Access group={group} onChanged={onChanged} />
      <NameDialog open={open === "rename"} group={group} onClose={close} onRenamed={onChanged} />
      <DeleteDialog open={open === "delete"} group={group} onClose={close} />
    </>
  );
}

function People({ group, onChanged }: { group: Details; onChanged: () => void }) {
  const [adding, setAdding] = useState(false);
  const { pending, region, send } = useRowChange(onChanged);
  return (
    <PageSection
      title="People"
      description="When you remove people, they immediately lose the access that only this group gives them, and what they run with it, such as schedules and public links, stops."
    >
      <div ref={region} tabIndex={-1} className={styles.list}>
        {group.people.length === 0 ? (
          <EmptyState title="Nobody yet">Add the people who need the same access.</EmptyState>
        ) : (
          <PeopleTable
            people={group.people}
            last={{
              header: "Take out",
              headerHidden: true,
              cell: ({ id, name }) => (
                <Button
                  variant="quiet"
                  pending={pending}
                  aria-label={`Take out ${name}`}
                  onClick={() => {
                    void send(
                      `${peopleGroupsPath}/${group.id}/members/${id}`,
                      { method: "DELETE" },
                      `${name} is not in “${group.name}” any more.`,
                      `${name} is still in the group.`,
                    );
                  }}
                >
                  Take out
                </Button>
              ),
            }}
          />
        )}
        <div>
          <Button
            icon="plus"
            onClick={() => {
              setAdding(true);
            }}
          >
            Add people
          </Button>
        </div>
      </div>
      <AddPeopleDialog
        open={adding}
        group={group}
        people={group.people}
        onClose={() => {
          setAdding(false);
        }}
        onAdded={() => {
          setAdding(false);
          onChanged();
        }}
      />
    </PageSection>
  );
}

function Access({ group, onChanged }: { group: Details; onChanged: () => void }) {
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const { pending, region, changeOfGroup } = useGrantChange(onChanged);
  const [chosen, setChosen] = useState("");
  const [level, setLevel] = useState<AccessLevel>("view");
  const others = (connections.data?.connections ?? []).filter(
    ({ id }) => !group.access.some(({ connection_id: given }) => given === id),
  );
  const selected = others.find(({ id }) => id === chosen);
  return (
    <PageSection
      title="Access to connections"
      description="Everyone in the group gets at least this much. A group never takes access away."
    >
      <div ref={region} tabIndex={-1} className={styles.list}>
        {group.access.length === 0 ? (
          <EmptyState title="Nothing yet">This group gives no access. Choose a connection.</EmptyState>
        ) : (
          <ListTable
            label="What this group gives"
            items={group.access}
            keyOf={({ connection_id: id }) => id}
            columns={[
              {
                header: "Connection",
                cell: ({ connection_id: id, name }) => <Link to={`/connections/${id}/access`}>{name}</Link>,
              },
              {
                header: "Access",
                cell: ({ connection_id: id, name, access }) => (
                  <LevelField
                    label={`access to ${name}`}
                    value={access}
                    options={givenLevels}
                    pending={pending}
                    onChange={(next) =>
                      changeOfGroup(
                        id,
                        group.id,
                        next,
                        `“${group.name}” now gives the access ${accessNames[next]} to ${name}.`,
                      )
                    }
                  />
                ),
              },
              {
                header: "Remove",
                headerHidden: true,
                cell: ({ connection_id: id, name }) => (
                  <Button
                    variant="quiet"
                    pending={pending}
                    aria-label={`Remove the access to ${name}`}
                    onClick={() => {
                      void changeOfGroup(id, group.id, undefined, `“${group.name}” gives nothing on ${name} any more.`);
                    }}
                  >
                    Remove
                  </Button>
                ),
              },
            ]}
          />
        )}
        <RoleNote people={group.people} />
        {connections.error !== undefined && (
          <p role="alert">The connections could not be loaded. {connections.error.message}</p>
        )}
        {others.length > 0 && (
          <form
            className={styles.give}
            aria-label="Give access"
            onSubmit={(event) => {
              event.preventDefault();
              if (selected !== undefined && !pending) {
                void changeOfGroup(
                  selected.id,
                  group.id,
                  level,
                  `“${group.name}” now gives the access ${accessNames[level]} to ${selected.name}.`,
                );
              }
            }}
          >
            <Select
              name="connection"
              label="Connection"
              value={selected?.id ?? ""}
              onChange={({ target }) => {
                setChosen(target.value);
              }}
              options={[
                { value: "", label: "Choose a connection" },
                ...others.map(({ id, name }) => ({ value: id, label: name })),
              ]}
            />
            <Select
              name="access"
              label="Access"
              value={level}
              onChange={({ target }) => {
                setLevel(target.value as AccessLevel);
              }}
              options={givenLevels}
            />
            <Button type="submit" pending={pending} aria-disabled={selected === undefined}>
              Give access
            </Button>
          </form>
        )}
      </div>
    </PageSection>
  );
}

function DeleteDialog({ open, group, onClose }: { open: boolean; group: Details; onClose: () => void }) {
  const { api } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  // Administrators have everything without the group, and who is deactivated has nothing.
  const affected =
    group.access.length === 0
      ? 0
      : group.people.filter(({ role, active }) => active && role !== "administrator").length;

  async function remove() {
    setPending(true);
    try {
      await api.request(`${peopleGroupsPath}/${group.id}`, { method: "DELETE" });
      toast("success", `The group “${group.name}” was deleted.`);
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
      title={`Delete “${group.name}”?`}
      confirmLabel="Delete group"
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
        {affected === 0
          ? "Nobody loses access."
          : `${countPeople(affected)} ${affected === 1 ? "immediately loses" : "immediately lose"} the access that only this group gives, and what they run with it, such as schedules and public links, stops.`}{" "}
        Their accounts stay, and so does the access that you gave them by hand. This cannot be undone.
      </p>
    </ConfirmDialog>
  );
}
