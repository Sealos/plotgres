import { useRef, useState } from "react";

import { describeError } from "../api/failures";
import type { AccessLevel, ConnectionDetails, Grant, UserAccount } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { accessLevels } from "../screens/ConnectionForm";
import { useSession } from "../session/session";
import type { Role } from "../shell/navigation";
import { roleNames } from "../shell/navigation";
import { Button, EmptyState, ListTable, Select, textOf, useToast } from "../ui";
import { accessNames } from "./access";
import styles from "./AccessEditor.module.css";

/** Viewers never get more than View, so nothing else is offered for them. */
const levelsFor = (role: Role | undefined) =>
  accessLevels
    .filter(({ value }) => role !== "viewer" || value === "none" || value === "view")
    .map(({ value }) => ({ value, label: accessNames[value] }));

/** Who may do what with a connection, beside its default. */
export function AccessEditor({ connection }: { connection: ConnectionDetails }) {
  const { api } = useSession();
  const toast = useToast();
  const path = `/api/connections/${connection.id}/grants`;
  const grants = useResource<{ grants: readonly Grant[] }>(path);
  const users = useResource<{ users: readonly UserAccount[] }>("/api/users");
  const [chosen, setChosen] = useState("");
  const [pending, setPending] = useState(false);
  const region = useRef<HTMLDivElement>(null);

  async function change(userId: string, name: string, access: AccessLevel | undefined) {
    setPending(true);
    try {
      await api.request(
        `${path}/${userId}`,
        access === undefined ? { method: "DELETE" } : { method: "PUT", body: { access } },
      );
      toast("success", access === undefined ? `${name} has the default access again.` : `${name} now has the access ${accessNames[access]}.`);
      setChosen("");
    } catch (error) {
      toast("error", `The access was not changed. ${describeError(error)}`);
    } finally {
      setPending(false);
      grants.reload();
      // The button that was pressed goes away with the change.
      region.current?.focus();
    }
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
                  <Select key={selected?.role} name="access" label="Access" defaultValue="view" options={levelsFor(selected?.role)} />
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
                      cell: (grant) => (
                        <LevelField
                          key={grant.access}
                          grant={grant}
                          pending={pending}
                          onChange={(access) => { void change(grant.user_id, grant.name, access); }}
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

/** Nothing changes until it is applied: the arrow keys alone already choose another level. */
function LevelField({
  grant: { name, role, access },
  pending,
  onChange,
}: {
  grant: Grant;
  pending: boolean;
  onChange: (access: AccessLevel) => void;
}) {
  const [chosen, setChosen] = useState(access);
  return (
    <span className={styles.change}>
      <select
        aria-label={`Access of ${name}`}
        className={styles.level}
        value={chosen}
        onChange={(event) => { setChosen(event.target.value as AccessLevel); }}
      >
        {/* A grant from before the user became a viewer can be higher. */}
        {accessLevels
          .filter(({ value }) => value === access || levelsFor(role).some((level) => level.value === value))
          .map(({ value }) => <option key={value} value={value}>{accessNames[value]}</option>)}
      </select>
      {chosen !== access && (
        <Button pending={pending} aria-label={`Change the access of ${name}`} onClick={() => { onChange(chosen); }}>
          Change
        </Button>
      )}
    </span>
  );
}
