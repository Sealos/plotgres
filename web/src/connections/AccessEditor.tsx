import { useState } from "react";

import type { AccessLevel, ConnectionDetails, Grant, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { roleNames } from "../shell/navigation";
import { Button, EmptyState, FormFields, ListTable, Select, textOf } from "../ui";
import { accessNames, levelsFor } from "./access";
import styles from "./AccessEditor.module.css";
import { LevelField } from "./LevelField";
import { useGrantChange } from "./useGrantChange";

/** Who may do what with a connection, beside its default. */
export function AccessEditor({ connection }: { connection: ConnectionDetails }) {
  const grants = useResource<{ grants: readonly Grant[] }>(`/api/connections/${connection.id}/grants`);
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const [chosen, setChosen] = useState("");
  const { pending, region, change: changeGrant } = useGrantChange(grants.reload);

  async function change(userId: string, name: string, access: AccessLevel | undefined) {
    const success = access === undefined ? `${name} has the default access again.` : `${name} now has the access ${accessNames[access]}.`;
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
        Everyone has the default access <strong>{accessNames[connection.default_access]}</strong>, unless they are listed
        here. Viewers never get more than View, and administrators can always do everything.
      </p>
      <ResourceView resource={grants} loading="Loading the access" failed="The access could not be loaded">
        {({ grants: items }) => {
          const candidates = (users.data?.users ?? []).filter(
            ({ id, role, active }) => active && role !== "administrator" && !items.some((grant) => grant.user_id === id),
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
                    onChange={(event) => { setChosen(event.target.value); }}
                    options={[
                      { value: "", label: "Choose a user" },
                      ...candidates.map(({ id, name, email, role }) => ({
                        value: id,
                        label: `${name} (${email}), ${roleNames[role].toLowerCase()}`,
                      })),
                    ]}
                  />
                  <FormFields saving={pending}>
                    <Select key={selected?.role} name="access" label="Access" defaultValue="view" options={levelsFor(selected?.role)} />
                  </FormFields>
                  <Button type="submit" pending={pending} aria-disabled={selected === undefined}>Give access</Button>
                </form>
              )}
              {items.length === 0 ? (
                <EmptyState title="No exceptions">Everyone has the default access.</EmptyState>
              ) : (
                <ListTable
                  label="Users with their own access"
                  items={items}
                  keyOf={({ user_id }) => user_id}
                  columns={[
                    { header: "User", cell: ({ name, email }) => <>{name} <span className={styles.email}>{email}</span></> },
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
                          onClick={() => { void change(user_id, name, undefined); }}
                        >
                          Remove
                        </Button>
                      ),
                    },
                  ]}
                />
              )}
            </>
          );
        }}
      </ResourceView>
    </div>
  );
}
