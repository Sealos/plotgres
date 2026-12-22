import { useEffect } from "react";
import { Link } from "react-router";

import type { ApiError } from "../api/errors";
import type { AccessLevel, UserAccount, UserConnection } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { accessNames, levelsFor } from "../connections/access";
import { LevelField } from "../connections/LevelField";
import { useGrantChange } from "../connections/useGrantChange";
import { Badge, EmptyState, type ListColumn, ListTable } from "../ui";
import styles from "./users.module.css";

/** What a user may do with each connection, and whether that is its default. */
export function UserAccess({ user, onRefused }: { user: UserAccount; onRefused: (error: ApiError) => void }) {
  const connections = useResource<{ connections: readonly UserConnection[] }>(`/api/users/${user.id}/connections`);
  const { pending, region, change } = useGrantChange(connections.reload);
  // Then nothing else about the user may stay on the page either.
  const { error } = connections;
  useEffect(() => {
    if (error?.status === 403) {
      onRefused(error);
    }
  }, [error, onRefused]);
  const administrator = user.role === "administrator";

  const columns: ListColumn<UserConnection>[] = [
    { header: "Connection", cell: ({ id, name }) => <Link to={`/connections/${id}/access`}>{name}</Link> },
    { header: "Can use", cell: ({ access }) => <Badge>{accessNames[access]}</Badge> },
  ];
  if (administrator) {
    columns.push({ header: "Because of", cell: () => "Their role" });
  } else {
    columns.push(
      { header: "Because of", cell: ({ grant }) => (grant === null ? "Default" : "Exception"), wideOnly: true },
      {
        header: "Change",
        cell: ({ id, name, default_access, grant }) => (
          <LevelField<AccessLevel | "default">
            label={`access to ${name}`}
            value={grant ?? "default"}
            options={[
              { value: "default", label: `Default (${accessNames[default_access]})` },
              ...levelsFor(user.role, grant ?? undefined),
            ]}
            pending={pending}
            onChange={(level) => {
              void (level === "default"
                ? change(id, user.id, undefined, `${user.name} has the default access to ${name} again.`)
                : change(id, user.id, level, `${user.name} now has the access ${accessNames[level]} to ${name}.`));
            }}
          />
        ),
      },
    );
  }

  return (
    <div ref={region} tabIndex={-1} className={styles.access}>
      <p>
        {administrator
          ? "Administrators can always do everything, on every connection."
          : "Each connection has a default access for everyone. Choose another level to make an exception for this user."}
        {user.role === "viewer" && " Viewers never get more than View."}
        {!user.active && " While the user is deactivated, none of this applies."}
      </p>
      <ResourceView resource={connections} loading="Loading the access" failed="The access could not be loaded">
        {({ connections: items }) =>
          items.length === 0 ? (
            <EmptyState title="No connections yet">There is no database to give access to.</EmptyState>
          ) : (
            <ListTable label={`What ${user.name} can use`} items={items} keyOf={({ id }) => id} columns={columns} />
          )
        }
      </ResourceView>
    </div>
  );
}
