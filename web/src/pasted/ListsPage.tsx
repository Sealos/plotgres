import { useState } from "react";

import { describeError } from "../api/failures";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { TimeAgo } from "../app/TimeAgo";
import { canEdit, mayExplore } from "../connections/access";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import {
  Badge,
  Button,
  ConfirmDialog,
  Dialog,
  EmptyState,
  ErrorState,
  IconButton,
  ListTable,
  Menu,
  MenuItem,
  useToast,
} from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./pasted.module.css";
import { PasteForm } from "./PasteForm";
import { RowsTable } from "./RowsTable";
import { inSql, type PastedList, type Row, typeNames } from "./types";
import { UsedBy } from "./Usage";
import { usePastedLists } from "./usePastedLists";

/** The lists that people pasted, to use them like tables. */
export function ListsPage() {
  usePageTitle("Lookup tables");
  const { user } = useSession();
  const lists = usePastedLists();
  const connections = useConnections().data?.connections;
  const mayPaste = connections?.some(({ access }) => mayExplore(access)) === true;
  const [search, setSearch] = useState("");
  /** The list whose dialog is open. */
  const [open, setOpen] = useState<
    { what: "show" | "replace" | "share" | "delete"; list: PastedList } | { what: "new" }
  >();
  const close = () => {
    setOpen(undefined);
  };
  const toast = useToast();
  /** Whether there is no database at all, and this person can change that. */
  const mayConnect = !mayPaste && connections !== undefined && user.role === "administrator";
  const create = mayPaste && (
    <Button
      variant="primary"
      icon="plus"
      onClick={() => {
        setOpen({ what: "new" });
      }}
    >
      New lookup table
    </Button>
  );
  const about = open === undefined || open.what === "new" ? undefined : open.list;

  /** Whether SQL is of any use to them there. */
  const mayWrite = ({ connection }: PastedList) =>
    connections?.some(({ id, access }) => id === connection.id && canEdit("sql", access)) === true;

  async function copy(name: string) {
    try {
      await navigator.clipboard.writeText(inSql(name));
      toast("success", `${inSql(name)} was copied. SQL reads it like a table.`);
    } catch {
      toast("error", `The browser did not allow copying. Write ${inSql(name)}.`);
    }
  }

  return (
    <>
      <PageHeader title="Lookup tables" actions={(lists.data?.lists.length ?? 0) > 0 && create}>
        {lists.data !== undefined && lists.data.lists.length > 0 && (
          <SearchField label="Search lookup tables" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      <ResourceView resource={lists} loading="Loading the lookup tables" failed="The lookup tables could not be loaded">
        {({ lists: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState
                title="No lookup tables yet"
                action={
                  mayConnect ? (
                    <LinkButton to="/connections/new" variant="primary">
                      Connect a database
                    </LinkButton>
                  ) : (
                    create
                  )
                }
              >
                {mayPaste || connections === undefined
                  ? "Paste cells from a spreadsheet, such as customer numbers or the targets of each month, and use them like a table in your questions. The database that you query is not changed."
                  : mayConnect
                    ? "Lookup tables belong to a connection. Connect a PostgreSQL database first."
                    : "Lookup tables belong to a connection. Ask an administrator for access to explore one."}
              </EmptyState>
            );
          }
          const found = items.filter(({ name, connection, columns, owner }) =>
            matches(search, name, connection.name, owner.name, ...columns.map((column) => column.name)),
          );
          return found.length === 0 ? (
            <EmptyState title="Nothing found">
              No lookup table has these words in its name, its columns or its connection.
            </EmptyState>
          ) : (
            <ListTable
              label="Lookup tables"
              items={found}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "Name",
                  cell: (list) => (
                    <RowName icon="list" detail={list.columns.map(({ name }) => name).join(", ")}>
                      <Button
                        variant="quiet"
                        className={styles.open}
                        onClick={() => {
                          setOpen({ what: "show", list });
                        }}
                      >
                        {list.name}
                      </Button>
                      {list.private && (
                        <>
                          {" "}
                          <Badge>Private</Badge>
                        </>
                      )}
                    </RowName>
                  ),
                },
                { header: "Connection", cell: ({ connection }) => connection.name },
                { header: "Rows", wideOnly: true, cell: ({ row_count: rows }) => rows.toLocaleString("en") },
                { header: "Owner", wideOnly: true, cell: ({ owner }) => owner.name },
                { header: "Changed", wideOnly: true, cell: ({ updated_at: at }) => <TimeAgo time={at} /> },
                {
                  header: "Actions",
                  headerHidden: true,
                  cell: (list) =>
                    (mayWrite(list) || list.may_change) && (
                      <Menu
                        label={`Actions for ${list.name}`}
                        trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${list.name}`} />}
                      >
                        {mayWrite(list) && (
                          <MenuItem
                            onSelect={() => {
                              void copy(list.name);
                            }}
                          >
                            Copy for SQL
                          </MenuItem>
                        )}
                        {list.may_change && (
                          <MenuItem
                            onSelect={() => {
                              setOpen({ what: "replace", list });
                            }}
                          >
                            Replace
                          </MenuItem>
                        )}
                        {list.private && list.may_change && (
                          <MenuItem
                            onSelect={() => {
                              setOpen({ what: "share", list });
                            }}
                          >
                            Share with the team
                          </MenuItem>
                        )}
                        {list.may_change && (
                          <MenuItem
                            danger
                            onSelect={() => {
                              setOpen({ what: "delete", list });
                            }}
                          >
                            Delete
                          </MenuItem>
                        )}
                      </Menu>
                    ),
                },
              ]}
            />
          );
        }}
      </ResourceView>
      <Dialog
        open={open?.what === "new" || open?.what === "replace"}
        wide
        title={open?.what === "replace" ? `Replace ${about?.name ?? ""}` : "New lookup table"}
        onClose={close}
      >
        <PasteForm
          list={open?.what === "replace" ? about : undefined}
          onCancel={close}
          onSaved={() => {
            close();
            lists.reload();
          }}
        />
      </Dialog>
      <Dialog open={open?.what === "show"} wide title={about?.name ?? ""} onClose={close}>
        {about !== undefined && <Contents list={about} mayWrite={mayWrite(about)} />}
      </Dialog>
      <ShareDialog list={open?.what === "share" ? about : undefined} onClose={close} onShared={lists.reload} />
      <DeleteDialog
        kind="lookup table"
        item={
          open?.what === "delete" && about !== undefined
            ? { path: `/api/lists/${about.id}`, name: about.name }
            : undefined
        }
        onClose={close}
        onDeleted={lists.reload}
      >
        <p>Its rows are deleted permanently. Only pasting them again brings them back.</p>
        {about?.private === false && (
          <p>
            After that, only administrators and people with SQL access can create a team lookup table with this name.
          </p>
        )}
        {about !== undefined && <UsedBy id={about.id} />}
      </DeleteDialog>
    </>
  );
}

/** The columns and the first rows. */
function Contents({ list, mayWrite }: { list: PastedList; mayWrite: boolean }) {
  const contents = useResource<PastedList & { rows: readonly Row[] | null }>(`/api/lists/${list.id}`);
  return (
    <div className={styles.form}>
      <p>
        {mayWrite && (
          <>
            In SQL, <code className={styles.code}>{inSql(list.name)}</code> is read like a table.{" "}
          </>
        )}
        The visual query builder can add it as a table, or filter by it.
      </p>
      <p>
        {list.private
          ? "Only you see it."
          : `It belongs to ${list.owner.name}. ${list.owner.name}, administrators and people with the access SQL to ${list.connection.name} can change it, and so what the questions show that use it.`}
      </p>
      <ResourceView resource={contents} loading="Loading the rows" failed="The rows could not be loaded">
        {({ columns, rows, row_count: count }) =>
          rows === null ? (
            <ErrorState title="The rows cannot be read">
              This server does not have the encryption key of the lookup table. If the key is being replaced just now,
              try again in a few minutes. Otherwise ask an administrator.
            </ErrorState>
          ) : (
            <>
              <p className={styles.note}>
                {rows.length < count
                  ? `The first ${String(rows.length)} of ${count.toLocaleString("en")} rows`
                  : count === 1
                    ? "1 row"
                    : `${String(count)} rows`}
              </p>
              <RowsTable
                label={`Rows of ${list.name}`}
                columns={columns}
                rows={rows}
                header={({ name, type }) => (
                  <>
                    {name}
                    <span className={styles.detail}>{typeNames[type]}</span>
                  </>
                )}
              />
            </>
          )
        }
      </ResourceView>
    </div>
  );
}

function ShareDialog({
  list,
  onClose,
  onShared,
}: {
  list: PastedList | undefined;
  onClose: () => void;
  onShared: () => void;
}) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const close = () => {
    setError(undefined);
    onClose();
  };
  async function share({ id, name }: PastedList) {
    setPending(true);
    try {
      await api.request(`/api/lists/${id}/share`, { method: "POST" });
      toast("success", `The team can use ${name} now.`);
      close();
      onShared();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }
  return (
    <ConfirmDialog
      open={list !== undefined}
      title={`Share ${list?.name ?? ""} with the team?`}
      confirmLabel="Share"
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => {
        if (list !== undefined) {
          void share(list);
        }
      }}
    >
      {`Everyone who can explore ${list?.connection.name ?? "the connection"} can then see and use it. You, administrators and people with SQL access can change it. It cannot become private again.`}
    </ConfirmDialog>
  );
}
