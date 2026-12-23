import { type ReactNode, useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { type Act, useItemActions } from "../app/ItemActions";
import { type Chosen, countOf, referTo, useReloadLibrary } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { useListSearch } from "../app/useListSearch";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, type ListColumn, ListTable, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./LibraryPage.module.css";

/** An item in a list that is not a part of the library of everybody. */
interface ListedItem extends Chosen {
  /** null for a dashboard. */
  connection: Named | null;
  updated_at: string;
  archived_at?: string;
  archived_by?: Named;
}

interface ListedPageProps {
  title: string;
  note: string;
  empty: string;
  items: Resource<{ items: readonly ListedItem[] }>;
  /** What can be done with those that are chosen. */
  buttons: (selected: readonly ListedItem[]) => ReactNode;
  /** Whether each one is a link. */
  canOpen: boolean;
  /** Beside the name and the kind. */
  columns: readonly ListColumn<ListedItem>[];
  dialogs: ReactNode;
}

/** A list from which several can be chosen. */
function ListedPage({ title, note, empty, items, buttons, canOpen, columns, dialogs }: ListedPageProps) {
  usePageTitle(title);
  const [search, setSearch] = useListSearch();
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const found = (items.data?.items ?? []).filter(({ name, owner, connection }) => matches(search, name, owner.name, connection?.name ?? ""));
  const selected = found.filter(({ id }) => chosen.has(id));
  return (
    <>
      <PageHeader title={title}><SearchField label={`Search ${title.toLowerCase()}`} value={search} onChange={setSearch} /></PageHeader>
      <p className={styles.note}>{note}</p>
      <div className={styles.chosen}>
        <span role="status">{selected.length > 0 && `${countOf(selected.length)} chosen`}</span>
        {selected.length > 0 && buttons(selected)}
        {selected.length < found.length && <Button variant="quiet" onClick={() => { setChosen(new Set(found.map(({ id }) => id))); }}>Choose all</Button>}
        {selected.length > 0 && <Button variant="quiet" onClick={() => { setChosen(new Set()); }}>Choose none</Button>}
      </div>
      <ResourceView resource={items} loading="Loading the list" failed="The list could not be loaded">
        {() => found.length === 0 ? (
          <EmptyState title={search === "" ? "Nothing here" : "Nothing found"}>{search === "" ? empty : "Nothing here fits the search."}</EmptyState>
        ) : (
          <ListTable
            label={title}
            items={found}
            keyOf={({ id }) => id}
            edge
            columns={[
              {
                header: "Name",
                cell: ({ id, kind, name }) => (
                  <span className={styles.item}>
                    <input
                      type="checkbox"
                      aria-label={`Choose ${name}`}
                      checked={chosen.has(id)}
                      onChange={() => { setChosen(new Set(chosen.has(id) ? [...chosen].filter((other) => other !== id) : [...chosen, id])); }}
                    />
                    <RowName icon={kind === "dashboard" ? "dashboards" : "questions"}>{canOpen ? <Link to={`/${kind}s/${id}`}>{name}</Link> : name}</RowName>
                  </span>
                ),
              },
              { header: "Kind", cell: ({ connection }) => (connection === null ? "Dashboard" : `Question on ${connection.name}`), wideOnly: true },
              ...columns,
            ]}
          />
        )}
      </ResourceView>
      {dialogs}
    </>
  );
}

const owner: ListColumn<ListedItem> = { header: "Owner", cell: (item) => item.owner.name };

const transfer = (act: Act, selected: readonly ListedItem[]) => (
  <>
    <Button icon="user" onClick={() => { act("transfer", selected); }}>Change the owner</Button>
    <Button icon="folder" onClick={() => { act("move", selected); }}>Move to a folder</Button>
  </>
);

/** For administrators: what is in the personal folders of others, for when someone leaves. */
export function OthersPage() {
  const items = useResource<{ items: readonly ListedItem[] }>("/api/library/private");
  const { act, dialogs } = useItemActions(items.reload);
  return (
    <ListedPage
      title="Private to others"
      note="What is in the personal folders of others. When someone leaves, take it over or give it to a colleague."
      empty="Nobody else has something private."
      items={items}
      canOpen
      buttons={(selected) => transfer(act, selected)}
      columns={[owner, { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true }]}
      dialogs={dialogs}
    />
  );
}

/** What was deleted and can come back. */
export function ArchivePage() {
  const { api, user } = useSession();
  const items = useResource<{ items: readonly ListedItem[] }>("/api/library/archive");
  const { act, dialogs } = useItemActions(items.reload);
  const reload = useReloadLibrary();
  const toast = useToast();
  const restore = async (selected: readonly ListedItem[]) => {
    try {
      await api.request("/api/library/restore", { method: "POST", body: { items: selected.map(referTo) } });
      toast("success", selected.length === 1 ? `${selected[0]?.name ?? ""} is back.` : `${countOf(selected.length)} are back.`);
      items.reload();
      reload();
    } catch (error) {
      toast("error", `Nothing was restored. ${describeError(error)}`);
    }
  };
  return (
    <ListedPage
      title="Archive"
      note="What was deleted, as far as you may change it. Restored, it is where it was, with its cards, its schedule and its alerts."
      empty="Nothing was deleted."
      items={items}
      canOpen={false}
      buttons={(selected) => (
        <>
          <Button icon="refresh" onClick={() => { void restore(selected); }}>Restore</Button>
          {selected.every((item) => item.owner.id === user.id || user.role === "administrator") && (
            <Button onClick={() => { act("delete-for-good", selected); }}>Delete for good</Button>
          )}
        </>
      )}
      columns={[owner, { header: "Deleted", cell: ({ archived_at, archived_by }) => archived_at !== undefined && <><TimeAgo time={archived_at} />{` by ${archived_by?.name ?? ""}`}</>, wideOnly: true }]}
      dialogs={dialogs}
    />
  );
}
