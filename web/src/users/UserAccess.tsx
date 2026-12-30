import { useEffect } from "react";
import { Link } from "react-router";

import type { ApiError } from "../api/errors";
import type { AccessLevel, UserAccount, UserConnection } from "../api/types";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { accessNames, levelsFor } from "../connections/access";
import { LevelField } from "../connections/LevelField";
import { useGrantChange } from "../connections/useGrantChange";
import type { Role } from "../shell/navigation";
import { Badge, EmptyState, type ListColumn, ListTable } from "../ui";
import { deciding, describeGroup, useProviderName } from "../groups/ofUser";
import { UserGroups } from "./UserGroups";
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
  const providerName = useProviderName();

  const columns: ListColumn<UserConnection>[] = [
    { header: "Connection", cell: ({ id, name }) => <Link to={`/connections/${id}/access`}>{name}</Link> },
    {
      header: "Effective access",
      cell: (connection) => (
        <>
          <Badge>{accessNames[connection.access]}</Badge>
          {/* On a phone there is no room for a column of reasons. */}
          {!administrator && fromGroups(connection, user.role).length > 0 && (
            <span className={styles.narrowOnly}>
              <Reasons connection={connection} role={user.role} providerName={providerName} />
            </span>
          )}
        </>
      ),
    },
  ];
  if (administrator) {
    columns.push({ header: "Source", cell: () => "Their role" });
  } else {
    columns.push(
      {
        header: "Source",
        cell: (connection) => <Reasons connection={connection} role={user.role} providerName={providerName} />,
        wideOnly: true,
      },
      {
        header: "Override",
        cell: ({ id, name, default_access, grant }) => (
          <LevelField<AccessLevel | "default">
            label={`access to ${name}`}
            value={grant ?? "default"}
            options={[
              { value: "default", label: `Default (${accessNames[default_access]})` },
              ...levelsFor(user.role, grant ?? undefined),
            ]}
            pending={pending}
            onChange={(level) =>
              level === "default"
                ? change(id, user.id, undefined, `${user.name} has the default access to ${name} again.`)
                : change(id, user.id, level, `${user.name} now has the access ${accessNames[level]} to ${name}.`)
            }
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
          : "Each connection has a default access for everyone. Choose another level to override it for this user. Groups can give more, and the highest counts, even if the override is None."}
        {user.role === "viewer" && " Viewers never get more than View."}
        {!user.active && " While the user is deactivated, none of this applies."}
      </p>
      <UserGroups user={user} onChanged={connections.reload} />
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

const fromGroups = ({ default_access: byDefault, grant, groups = [] }: UserConnection, role: Role) =>
  deciding(groups, grant ?? byDefault, role);

/** What decides the access, and what else there is. */
function Reasons({
  connection,
  role,
  providerName,
}: {
  connection: UserConnection;
  role: Role;
  providerName: (id: string) => string;
}) {
  const { default_access: byDefault, grant } = connection;
  const byHand = grant === null ? "Default" : "Override";
  const higher = fromGroups(connection, role);
  return higher.length === 0 ? (
    byHand
  ) : (
    <>
      {higher.length === 1 ? "Group" : "Groups"} {higher.map((group) => describeGroup(group, providerName)).join(", ")}
      <span className={styles.aside}>
        {byHand}: {accessNames[grant ?? byDefault]}
      </span>
    </>
  );
}
