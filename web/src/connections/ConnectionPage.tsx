import { useCallback } from "react";
import { useNavigate, useParams } from "react-router";

import { type ConnectionSummary, hasDetails } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { FilesNote } from "../files/FromFiles";
import { NotFoundPage } from "../pages/NotFoundPage";
import { SchemaBrowser } from "../schema/SchemaBrowser";
import { useTablePreview } from "../schema/TablePreview";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { EmptyState, Tabs } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { canEdit, newQuestionPath } from "./access";
import { AccessEditor } from "./AccessEditor";
import { ConnectionEditor } from "./ConnectionEditor";
import styles from "./ConnectionPage.module.css";
import { DatabaseUser } from "./DatabaseUser";
import { ForeignDatabases } from "./ForeignDatabases";
import { RightsNote } from "./RightsNote";
import { useSchema } from "./useSchema";

const sections = ["settings", "access", "schema", "user", "databases"] as const;
type Section = (typeof sections)[number];

const back = { to: "/connections", label: "Go to the connections" };

export function NewConnectionPage() {
  usePageTitle("New connection");
  const { user } = useSession();
  if (user.role !== "administrator") {
    return <NotFoundPage />;
  }
  return (
    <>
      <PageHeader title="New connection" description="Connect a PostgreSQL database that Plotgres can query." />
      <ConnectionEditor />
    </>
  );
}

/** Settings, access and schema for administrators, only the schema for others. */
export function ConnectionPage() {
  const { id = "", section = "" } = useParams();
  const connection = useResource<ConnectionSummary>(`/api/connections/${encodeURIComponent(id)}`);
  const { reload } = connection;
  const { reload: reloadList } = useConnections();
  const onRightsChecked = useCallback(() => {
    reload();
    reloadList();
  }, [reload, reloadList]);
  usePageTitle(connection.data?.name ?? "Connection");
  if (section !== "" && !sections.some((known) => known === section)) {
    return <NotFoundPage />;
  }
  return (
    <ResourceView
      resource={connection}
      loading="Loading the connection"
      failed="The connection could not be loaded"
      back={back}
    >
      {(data) => (
        <Connection
          key={data.id}
          connection={data}
          section={section === "" ? "settings" : (section as Section)}
          onRightsChecked={onRightsChecked}
        />
      )}
    </ResourceView>
  );
}

function Connection({
  connection,
  section,
  onRightsChecked,
}: {
  connection: ConnectionSummary;
  section: Section;
  onRightsChecked: () => void;
}) {
  const { user } = useSession();
  const navigate = useNavigate();
  const { id, name, access } = connection;
  const details = user.role === "administrator" && hasDetails(connection) ? connection : undefined;
  return (
    <>
      <PageHeader
        title={name}
        actions={
          canEdit("builder", access) && (
            <>
              {canEdit("sql", access) && <LinkButton to={newQuestionPath("sql", id)}>Write SQL</LinkButton>}
              <LinkButton to={newQuestionPath("builder", id)} icon="plus">
                New question
              </LinkButton>
            </>
          )
        }
      />
      {user.role === "administrator" && <FilesNote kind="connection" id={id} />}
      {details !== undefined && section !== "user" && <RightsNote connection={details} onHidden={onRightsChecked} />}
      {details !== undefined ? (
        <Tabs
          label="Connection"
          selected={section}
          onSelect={(next) => {
            void navigate(next === "settings" ? `/connections/${id}` : `/connections/${id}/${next}`);
          }}
          tabs={[
            { id: "settings", label: "Settings", content: <ConnectionEditor connection={details} /> },
            { id: "access", label: "Access", content: <AccessEditor connection={details} /> },
            { id: "schema", label: "Schema", content: <Schema connectionId={id} /> },
            {
              id: "user",
              label: "Database user",
              content: <DatabaseUser connection={details} onLooked={onRightsChecked} />,
            },
            { id: "databases", label: "Other databases", content: <ForeignDatabases connection={details} /> },
          ]}
        />
      ) : access === "view" ? (
        <EmptyState title="You can use the questions of this connection">
          To see its tables, you need more access. An administrator can give it to you.
        </EmptyState>
      ) : (
        <Schema connectionId={id} />
      )}
    </>
  );
}

function Schema({ connectionId }: { connectionId: string }) {
  const schema = useSchema(connectionId);
  const { preview, onPreview } = useTablePreview(connectionId);
  return (
    <>
      <div className={styles.schema}>
        <SchemaBrowser {...schema} onPreview={onPreview} />
      </div>
      {preview}
    </>
  );
}
