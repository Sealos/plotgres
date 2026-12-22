import { useState } from "react";
import { Link } from "react-router";

import type { ConnectionDetails, ConnectionSummary } from "../api/types";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Badge, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { accessNames, newQuestionPath } from "./access";

const writeColumn: ListColumn<ConnectionSummary> = {
  header: "Query",
  cell: ({ id, name, access }) =>
    access === "sql" && <Link to={newQuestionPath(id)} aria-label={`Write SQL on ${name}`}>Write SQL</Link>,
};

const canExplore = ({ access }: ConnectionSummary) => access === "explore" || access === "sql";

export function ConnectionsPage() {
  usePageTitle("Connections");
  const { user } = useSession();
  const connections = useConnections();
  const [deleting, setDeleting] = useState<ConnectionSummary>();
  const administrator = user.role === "administrator";

  const nameColumn: ListColumn<ConnectionSummary> = {
    header: "Name",
    cell: (connection) =>
      canExplore(connection) ? <Link to={`/connections/${connection.id}`}>{connection.name}</Link> : connection.name,
  };
  const columns: readonly ListColumn<ConnectionSummary>[] = administrator
    ? [
        nameColumn,
        {
          header: "Database",
          cell: (connection) => {
            const { host, port, database } = connection as ConnectionDetails;
            return <code>{`${host}:${String(port)}/${database}`}</code>;
          },
          wideOnly: true,
        },
        { header: "User", cell: (connection) => <code>{(connection as ConnectionDetails).username}</code>, wideOnly: true },
        {
          header: "Default access",
          cell: (connection) => <Badge>{accessNames[(connection as ConnectionDetails).default_access]}</Badge>,
          wideOnly: true,
        },
        writeColumn,
        {
          header: "Actions",
          cell: (connection) => (
            <Menu
              label={`Actions for ${connection.name}`}
              trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${connection.name}`} />}
            >
              <MenuItem danger onSelect={() => { setDeleting(connection); }}>Delete</MenuItem>
            </Menu>
          ),
        },
      ]
    : [
        nameColumn,
        { header: "Your access", cell: ({ access }) => <Badge>{accessNames[access]}</Badge> },
        writeColumn,
      ];

  return (
    <>
      <PageHeader
        title="Connections"
        actions={administrator && <LinkButton to="/connections/new" icon="plus">New connection</LinkButton>}
      />
      <ResourceView resource={connections} loading="Loading the connections" failed="The connections could not be loaded">
        {({ connections: items }) =>
          items.length === 0 ? (
            <EmptyState
              title="No connections yet"
              action={administrator && <LinkButton to="/connections/new" variant="primary">Connect a database</LinkButton>}
            >
              {administrator
                ? "A connection is a PostgreSQL database that Plotgres can read. Use a role that can only read."
                : "An administrator has to give you access to a database first."}
            </EmptyState>
          ) : (
            <ListTable label="Connections" items={items} keyOf={({ id }) => id} columns={columns} />
          )
        }
      </ResourceView>
      <DeleteDialog
        kind="connection"
        item={deleting && { path: `/api/connections/${deleting.id}`, name: deleting.name }}
        onClose={() => { setDeleting(undefined); }}
        onDeleted={connections.reload}
      >
        <p>
          Plotgres forgets its settings, its password and who may use it. The database itself does not change. A
          connection that still has questions cannot be deleted.
        </p>
      </DeleteDialog>
    </>
  );
}
