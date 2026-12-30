import { useState } from "react";
import { Link } from "react-router";

import { type ConnectionSummary, hasDetails, type RightsCheck } from "../api/types";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { PageSection } from "../app/PageSection";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { inDemo } from "../demo";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Badge, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { accessNames, canEdit, newQuestionPath } from "./access";
import { NextSteps } from "./NextSteps";
import { excessWords, worstExcess } from "./rights";
import styles from "./ConnectionsPage.module.css";

const askColumn: ListColumn<ConnectionSummary> = {
  header: "Ask",
  cell: ({ id, name, access }) => (
    <span className={styles.ask}>
      {canEdit("builder", access) && (
        <Link to={newQuestionPath("builder", id)} aria-label={`New question on ${name}`}>
          New question
        </Link>
      )}
      {canEdit("sql", access) && (
        <Link to={newQuestionPath("sql", id)} aria-label={`Write SQL on ${name}`}>
          Write SQL
        </Link>
      )}
    </span>
  ),
};

/** Beside the name of a connection whose database user can do more than read. */
function RightsMark({ check }: { check: RightsCheck | undefined }) {
  const worst = worstExcess(check);
  return (
    worst !== undefined && (
      <>
        {" "}
        <Badge tone="warning">{excessWords[worst].short}</Badge>
      </>
    )
  );
}

const canExplore = ({ access }: ConnectionSummary) => canEdit("builder", access);

export function ConnectionsPage() {
  usePageTitle("Connections");
  const { user } = useSession();
  const connections = useConnections();
  const [deleting, setDeleting] = useState<ConnectionSummary>();
  const administrator = user.role === "administrator";

  const nameColumn: ListColumn<ConnectionSummary> = {
    header: "Name",
    cell: (connection) => (
      <RowName icon="connections">
        {canExplore(connection) ? <Link to={`/connections/${connection.id}`}>{connection.name}</Link> : connection.name}
        {hasDetails(connection) && <RightsMark check={connection.rights_check} />}
      </RowName>
    ),
  };
  const columns: readonly ListColumn<ConnectionSummary>[] = administrator
    ? [
        nameColumn,
        {
          header: "Database",
          long: true,
          cell: (connection) =>
            hasDetails(connection) && (
              <code>{`${connection.host}:${String(connection.port)}/${connection.database}`}</code>
            ),
          wideOnly: true,
          needs: 52,
        },
        {
          header: "User",
          cell: (connection) => hasDetails(connection) && <code>{connection.username}</code>,
          wideOnly: true,
          needs: 52,
        },
        {
          header: "Default access",
          cell: (connection) => hasDetails(connection) && <Badge>{accessNames[connection.default_access]}</Badge>,
          wideOnly: true,
        },
        askColumn,
        {
          header: "Actions",
          headerHidden: true,
          cell: (connection) => (
            <Menu
              label={`Actions for ${connection.name}`}
              trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${connection.name}`} />}
            >
              <MenuItem
                danger
                onSelect={() => {
                  setDeleting(connection);
                }}
              >
                Delete
              </MenuItem>
            </Menu>
          ),
        },
      ]
    : [nameColumn, { header: "Your access", cell: ({ access }) => <Badge>{accessNames[access]}</Badge> }, askColumn];

  return (
    <>
      <PageHeader
        title="Connections"
        {...(inDemo && { description: "The demo runs in your browser, so it can only use these databases." })}
        actions={
          administrator && (
            <LinkButton to="/connections/new" variant="primary" icon="plus">
              New connection
            </LinkButton>
          )
        }
      />
      <ResourceView
        resource={connections}
        loading="Loading the connections"
        failed="The connections could not be loaded"
      >
        {({ connections: items }) =>
          items.length === 0 ? (
            <EmptyState
              title="No connections yet"
              action={
                administrator && (
                  <LinkButton to="/connections/new" variant="primary">
                    Connect a database
                  </LinkButton>
                )
              }
            >
              {administrator
                ? "A connection is a PostgreSQL database that Plotgres can read. Use a role that can only read."
                : "An administrator has to give you access to a database first."}
            </EmptyState>
          ) : (
            <>
              <NextSteps connections={items} />
              <ListTable label="Connections" items={items} keyOf={({ id }) => id} columns={columns} edge />
            </>
          )
        }
      </ResourceView>
      {inDemo && (
        <div style={{ marginBlockStart: "var(--space-6)" }}>
          <PageSection title="Both in one question">
            <p>
              Shop also has the table <code>support.tickets</code>, which it reads from Support. The demo does this with{" "}
              <code>file_fdw</code>. An installation uses <code>postgres_fdw</code>: see{" "}
              <a href="https://plotgres.com/combine-databases/">Combine databases</a>.
            </p>
          </PageSection>
        </div>
      )}
      <DeleteDialog
        kind="connection"
        item={deleting && { path: `/api/connections/${deleting.id}`, name: deleting.name }}
        onClose={() => {
          setDeleting(undefined);
        }}
        onDeleted={connections.reload}
      >
        <p>
          This deletes its settings, its password, its access rules and the lookup tables that people added to it. The
          database itself does not change. A connection that still has questions cannot be deleted.
        </p>
      </DeleteDialog>
    </>
  );
}
