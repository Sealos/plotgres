import { useState } from "react";
import { Link } from "react-router";

import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { useItemActions } from "../app/ItemActions";
import { type Chosen, countOf } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { TimeAgo } from "../app/TimeAgo";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, ListTable } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./LibraryPage.module.css";

/** An item in a list that the library itself has. */
export interface ListedItem extends Chosen {
  owner: Named;
  /** null for a dashboard. */
  connection: Named | null;
  updated_at: string;
}

/** For administrators: what is in the personal folders of others, for when someone leaves. */
export function OthersPage() {
  usePageTitle("Private to others");
  const items = useResource<{ items: readonly ListedItem[] }>("/api/library/private");
  const { act, dialogs } = useItemActions(items.reload);
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const all = items.data?.items ?? [];
  const selected = all.filter(({ id }) => chosen.has(id));
  const owners = [...new Map(all.map(({ owner }) => [owner.id, owner])).values()].sort((a, b) => a.name.localeCompare(b.name));
  return (
    <>
      <PageHeader title="Private to others" />
      <p className={styles.note}>What is in the personal folders of others. When someone leaves, take it over or give it to a colleague.</p>
      <div role="status" className={styles.chosen} data-empty={selected.length === 0 || undefined}>
        {selected.length > 0 && (
          <>
            <span>{countOf(selected.length)} chosen</span>
            <Button icon="user" onClick={() => { act("transfer", selected); }}>Change the owner</Button>
            <Button icon="folder" onClick={() => { act("move", selected); }}>Move to a folder</Button>
            <Button variant="quiet" onClick={() => { setChosen(new Set()); }}>Choose none</Button>
          </>
        )}
      </div>
      <ResourceView resource={items} loading="Loading the items" failed="The items could not be loaded">
        {() => all.length === 0 ? (
          <EmptyState title="Nothing here">Nobody else has something private.</EmptyState>
        ) : (
          <ListTable
            label="Private to others"
            items={all}
            groups={owners.map((owner) => ({ key: owner.id, title: owner.name, items: all.filter((item) => item.owner.id === owner.id) }))}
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
                    <RowName icon={kind === "dashboard" ? "dashboards" : "questions"}><Link to={`/${kind}s/${id}`}>{name}</Link></RowName>
                  </span>
                ),
              },
              { header: "Kind", cell: ({ connection }) => (connection === null ? "Dashboard" : `Question on ${connection.name}`), wideOnly: true },
              { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
            ]}
          />
        )}
      </ResourceView>
      {dialogs}
    </>
  );
}
