import { useState } from "react";
import { Link } from "react-router";

import type { AccessLevel, ConnectionDetails, GroupGrant, Grants, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { pageOf, type PeopleGroup, peopleGroupsPath } from "../groups/groups";
import { roleNames } from "../shell/navigation";
import { Badge, Button, EmptyState, FormFields, ListTable, Select, textOf } from "../ui";
import { useProviderName } from "../groups/ofUser";
import { accessNames, cappedBy, givenLevels, levelsFor } from "./access";
import styles from "./AccessEditor.module.css";
import { LevelField } from "./LevelField";
import { useGrantChange } from "./useGrantChange";

/** Who may do what with a connection, beside its default. */
export function AccessEditor({ connection }: { connection: ConnectionDetails }) {
  const grants = useResource<Grants>(`/api/connections/${connection.id}/grants`);
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const [chosen, setChosen] = useState("");
  const { pending, region, change: changeGrant } = useGrantChange(grants.reload);

  async function change(userId: string, name: string, access: AccessLevel | undefined) {
    const success =
      access === undefined
        ? `${name} has the default access again.`
        : `${name} now has the access ${accessNames[access]}.`;
    const saved = await changeGrant(connection.id, userId, access, success);
    if (saved) {
      // Someone else can be chosen by now.
      setChosen((current) => (current === userId ? "" : current));
    }
    return saved;
  }

  return (
    <div ref={region} tabIndex={-1} className={styles.access}>
      <p>
        Everyone has the default access <strong>{accessNames[connection.default_access]}</strong>, unless they are
        listed here or in a group. Viewers never get more than View, and administrators can always do everything.
      </p>
      <ResourceView resource={grants} loading="Loading the access" failed="The access could not be loaded">
        {({ grants: items, groups = [], members = [] }) => {
          const candidates = (users.data?.users ?? []).filter(
            ({ id, role, active }) =>
              active && role !== "administrator" && !items.some((grant) => grant.user_id === id),
          );
          const selected = candidates.find(({ id }) => id === chosen);
          return (
            <>
              {users.error !== undefined && <p role="alert">The users could not be loaded. {users.error.message}</p>}
              {candidates.length > 0 && (
                <form
                  className={styles.add}
                  aria-label="Give access"
                  onSubmit={(event) => {
                    event.preventDefault();
                    const access = textOf(new FormData(event.currentTarget), "access") as AccessLevel;
                    if (selected !== undefined && !pending) {
                      void change(selected.id, selected.name, access);
                    }
                  }}
                >
                  <Select
                    name="user"
                    label="User"
                    value={chosen}
                    onChange={(event) => {
                      setChosen(event.target.value);
                    }}
                    options={[
                      { value: "", label: "Choose a user" },
                      ...candidates.map(({ id, name, email, role }) => ({
                        value: id,
                        label: `${name} (${email}), ${roleNames[role].toLowerCase()}`,
                      })),
                    ]}
                  />
                  <FormFields saving={pending}>
                    <Select
                      key={selected?.role}
                      name="access"
                      label="Access"
                      defaultValue="view"
                      options={levelsFor(selected?.role)}
                    />
                  </FormFields>
                  <Button type="submit" pending={pending} aria-disabled={selected === undefined}>
                    Give access
                  </Button>
                </form>
              )}
              {items.length === 0 ? (
                <EmptyState title="No overrides">
                  {groups.length === 0
                    ? "Everyone has the default access."
                    : "Nobody has access of their own. The groups below give access."}
                </EmptyState>
              ) : (
                <ListTable
                  label="Users with their own access"
                  items={items}
                  keyOf={({ user_id }) => user_id}
                  columns={[
                    {
                      header: "User",
                      cell: ({ name, email }) => (
                        <>
                          {name} <span className={styles.email}>{email}</span>
                        </>
                      ),
                    },
                    { header: "Role", cell: ({ role }) => roleNames[role], wideOnly: true },
                    {
                      header: "Access",
                      cell: ({ user_id, name, role, access }) => (
                        <LevelField
                          label={`access of ${name}`}
                          value={access}
                          options={levelsFor(role, access)}
                          pending={pending}
                          onChange={(chosen) => change(user_id, name, chosen)}
                        />
                      ),
                    },
                    {
                      header: "Remove",
                      cell: ({ user_id, name }) => (
                        <Button
                          variant="quiet"
                          pending={pending}
                          aria-label={`Remove the access of ${name}`}
                          onClick={() => {
                            void change(user_id, name, undefined);
                          }}
                        >
                          Remove
                        </Button>
                      ),
                    },
                  ]}
                />
              )}
              <Groups connection={connection} groups={groups} members={members} onChanged={grants.reload} />
            </>
          );
        }}
      </ResourceView>
    </div>
  );
}

/** What groups give on a connection, and who has it from them. */
function Groups({
  connection,
  groups,
  members,
  onChanged,
}: {
  connection: ConnectionDetails;
  groups: readonly GroupGrant[];
  members: NonNullable<Grants["members"]>;
  onChanged: () => void;
}) {
  const here = useResource<{ groups: readonly PeopleGroup[] }>(peopleGroupsPath);
  const providerName = useProviderName();
  const { pending, region, changeOfGroup } = useGrantChange(onChanged);
  const [chosen, setChosen] = useState("");
  const candidates = (here.data?.groups ?? []).filter(({ id }) => !groups.some((group) => group.id === id));
  const selected = candidates.find(({ id }) => id === chosen);
  return (
    <div ref={region} tabIndex={-1} className={styles.access}>
      <h2>Through groups</h2>
      <p>
        {groups.length === 0
          ? "No group gives access to this connection."
          : "Everyone in these groups gets at least this access, beside what is above. The highest counts."}{" "}
        <Link to="/users/groups">All groups</Link>
      </p>
      {here.error !== undefined && <p role="alert">The groups could not be loaded. {here.error.message}</p>}
      {candidates.length > 0 && (
        <form
          className={styles.add}
          aria-label="Give access to a group"
          onSubmit={(event) => {
            event.preventDefault();
            const access = textOf(new FormData(event.currentTarget), "group_access") as AccessLevel;
            if (selected !== undefined && !pending) {
              void changeOfGroup(
                connection.id,
                selected.id,
                access,
                `“${selected.name}” now gives the access ${accessNames[access]}.`,
              );
            }
          }}
        >
          <Select
            name="group"
            label="Group"
            value={selected?.id ?? ""}
            onChange={({ target }) => {
              setChosen(target.value);
            }}
            options={[
              { value: "", label: "Choose a group" },
              ...candidates.map(({ id, name }) => ({ value: id, label: name })),
            ]}
          />
          <FormFields saving={pending}>
            <Select name="group_access" label="Access of the group" defaultValue="view" options={givenLevels} />
          </FormFields>
          <Button type="submit" pending={pending} aria-disabled={selected === undefined}>
            Give access
          </Button>
        </form>
      )}
      {groups.length > 0 && (
        <ListTable
          label="Groups with access"
          items={groups}
          keyOf={({ id }) => id}
          columns={[
            {
              header: "Group",
              cell: (group) => (
                <>
                  <Link to={pageOf(group)}>{group.group}</Link>{" "}
                  <span className={styles.email}>
                    {group.provider === null ? "Made here" : providerName(group.provider)}
                  </span>
                </>
              ),
            },
            {
              header: "Access",
              cell: ({ id, provider, group, access }) =>
                provider !== null ? (
                  accessNames[access]
                ) : (
                  <LevelField
                    label={`access of the group ${group}`}
                    value={access}
                    options={givenLevels}
                    pending={pending}
                    onChange={(next) =>
                      changeOfGroup(connection.id, id, next, `“${group}” now gives the access ${accessNames[next]}.`)
                    }
                  />
                ),
            },
            {
              header: "Remove",
              cell: ({ id, provider, group }) =>
                provider === null && (
                  <Button
                    variant="quiet"
                    pending={pending}
                    aria-label={`Remove the access of the group ${group}`}
                    onClick={() => {
                      void changeOfGroup(connection.id, id, undefined, `“${group}” gives nothing here any more.`);
                    }}
                  >
                    Remove
                  </Button>
                ),
            },
          ]}
        />
      )}
      {members.length > 0 && (
        <ListTable
          label="People in these groups"
          items={members}
          keyOf={({ id, user_id }) => `${id} ${user_id}`}
          columns={[
            {
              header: "User",
              cell: ({ user_id, name, email, active }) => (
                <>
                  <Link to={`/users/${user_id}/access`}>{name}</Link> <span className={styles.email}>{email}</span>
                  {active === false && (
                    <>
                      {" "}
                      <Badge tone="warning">Deactivated</Badge>
                    </>
                  )}
                </>
              ),
            },
            { header: "Role", cell: ({ role }) => roleNames[role], wideOnly: true },
            {
              header: "Source",
              cell: ({ group, role, access }) =>
                role === "administrator"
                  ? "Their role, whatever the group gives"
                  : `${group}: ${accessNames[cappedBy(role, access)]}`,
            },
          ]}
        />
      )}
    </div>
  );
}
