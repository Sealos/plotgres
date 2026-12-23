import { type ReactNode, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import type { Folder } from "../api/types";
import { ActiveFilters } from "../app/ActiveFilters";
import { nameOfFolder, pathTo, personalFolder, topFolder } from "../app/folders";
import { ItemMenu, mayChange, useItemActions } from "../app/ItemActions";
import { fits, iconOf, isQuestion, type LibraryItem, pathOfItem, readFacets, useDashboards, useFolders, useQuestions } from "../app/library";
import { chosenFrom, countOf, startDrag } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { PrivateMark, RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { Tags } from "../app/Tags";
import { TimeAgo } from "../app/TimeAgo";
import { useDropTarget } from "../app/useDropTarget";
import { useListSearch } from "../app/useListSearch";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { type FolderAction, FolderDialogs } from "./FolderDialogs";
import styles from "./LibraryPage.module.css";
import { OthersPage } from "./OthersPage";

type Row = { folder: Folder } | { item: LibraryItem };

const keyOf = (row: Row) => ("folder" in row ? row.folder.id : `${chosenFrom(row.item).kind} ${row.item.id}`);

const personal: Folder = { id: personalFolder, name: "Personal", parent_id: null };

/** Questions and dashboards together, folder by folder. */
export function LibraryPage() {
  const { user } = useSession();
  const [params] = useSearchParams();
  return params.get("view") === "others" && user.role === "administrator" ? <OthersPage /> : <FolderPage />;
}

function FolderPage() {
  const { user } = useSession();
  const navigate = useNavigate();
  const wide = useWide();
  const dashboards = useDashboards();
  const questions = useQuestions();
  const { folders } = useFolders();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const [search, setSearch] = useListSearch();
  const { act, dialogs } = useItemActions();
  const [folderAction, setFolderAction] = useState<{ action: FolderAction; folder: Folder; open: boolean }>();
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const canEdit = user.role !== "viewer";

  const isPersonal = facets.folder === personalFolder;
  const path = isPersonal ? [personal] : pathTo(folders, facets.folder ?? topFolder);
  const open = path.at(-1) ?? folders.find(({ id }) => id === topFolder);
  const isTop = open?.id === topFolder;
  const title = open === undefined || isTop ? "Library" : open.name;
  usePageTitle(title);

  const items: readonly LibraryItem[] = [...(dashboards.data?.dashboards ?? []), ...(questions.data?.questions ?? [])].sort((a, b) => a.name.localeCompare(b.name));
  /** A search looks into the folders inside too. */
  const isSearching = search !== "" || facets.tags !== undefined;
  const found = items.filter((item) =>
    fits(item, { ...facets, folder: open?.id ?? topFolder }, folders) &&
    (isSearching || open === undefined || item.folder_id === open.id) &&
    matches(search, item.name, item.description, "connection" in item ? item.connection.name : "", ...item.tags));
  const inside = isSearching ? [] : folders.filter(({ parent_id }) => parent_id !== null && parent_id === open?.id);
  /** What was chosen and can still be seen. */
  const selected = found.filter((item) => chosen.has(keyOf({ item })));

  const setAction = (action: FolderAction) => {
    if (open !== undefined) {
      setFolderAction({ action, folder: open, open: true });
    }
  };
  const toggle = (item: LibraryItem) => {
    const next = new Set(chosen);
    if (!next.delete(keyOf({ item }))) {
      next.add(keyOf({ item }));
    }
    setChosen(next);
  };

  const columns: ListColumn<Row>[] = [
    {
      header: "Name",
      cell: (row) => "folder" in row ? (
        <FolderName folder={row.folder} canDrop={canEdit} />
      ) : (
        <span
          className={styles.item}
          onDragStart={(event) => { startDrag(event.dataTransfer, (selected.includes(row.item) ? selected : [row.item]).map(chosenFrom)); }}
        >
          {canEdit && (
            <input
              type="checkbox"
              aria-label={`Choose ${row.item.name}`}
              disabled={!mayChange(row.item, user.role)}
              checked={selected.includes(row.item)}
              onChange={() => { toggle(row.item); }}
            />
          )}
          <RowName icon={iconOf(row.item)} detail={isSearching ? nameOfFolder(folders, row.item.folder_id) : row.item.description}>
            <Link to={pathOfItem(row.item)}>{row.item.name}</Link>
            <PrivateMark item={row.item} />
          </RowName>
        </span>
      ),
    },
    { header: "Tags", cell: (row) => "item" in row && <Tags tags={row.item.tags} />, wideOnly: true },
    { header: "Kind", cell: (row) => ("folder" in row ? "Folder" : isQuestion(row.item) ? `Question on ${row.item.connection.name}` : "Dashboard"), wideOnly: true },
    { header: "Last change", cell: (row) => "item" in row && <TimeAgo time={row.item.updated_at} />, wideOnly: true },
  ];
  if (canEdit) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      cell: (row) => "item" in row && mayChange(row.item, user.role) && <ItemMenu item={row.item} onAct={act} />,
    });
  }

  const rows: { title: string; items: readonly Row[] }[] = [
    { title: "Folders", items: inside.map((folder) => ({ folder })) },
    { title: "Questions and dashboards", items: found.map((item) => ({ item })) },
  ].filter((group) => group.items.length > 0);

  const menu: ReactNode = canEdit && open !== undefined && !isPersonal && (!isTop || user.role === "administrator") && (
    <Menu label="Library" trigger={(props) => <IconButton {...props} icon="more" label={isTop ? "More for the library" : "More for this folder"} />}>
      {!isTop && <MenuItem onSelect={() => { setAction("rename"); }}>Rename folder</MenuItem>}
      {!isTop && <MenuItem onSelect={() => { setAction("move"); }}>Move folder</MenuItem>}
      {user.role === "administrator" && <MenuItem onSelect={() => { setAction("tags"); }}>Rename or merge a tag</MenuItem>}
      {!isTop && <MenuItem danger onSelect={() => { setAction("delete"); }}>Delete folder</MenuItem>}
    </Menu>
  );

  return (
    <>
      <PageHeader title={title} actions={canEdit && !isPersonal && <>{<Button icon="plus" onClick={() => { setAction("create"); }}>New folder</Button>}{menu}</>}>
        <SearchField label="Search the library" value={search} onChange={setSearch} />
      </PageHeader>
      {isPersonal && <p className={styles.note}>Only you and administrators can see what is here. Move something to a folder of the team to share it.</p>}
      {path.length > 1 && (
        <nav aria-label="Folders above" className={styles.path}>
          {path.slice(0, -1).map((folder) => <FolderCrumb key={folder.id} folder={folder} canDrop={canEdit} />)}
          <span aria-current="true">{open?.name}</span>
        </nav>
      )}
      <ActiveFilters facets={facets} folders={folders} address={params} withFolder={false} />
      <div role="status" className={styles.chosen} data-empty={selected.length === 0 || undefined}>
        {selected.length > 0 && (
          <>
            <span>{countOf(selected.length)} chosen</span>
            <Button icon="folder" onClick={() => { act("move", selected.map(chosenFrom)); }}>Move to a folder</Button>
            <Button variant="quiet" onClick={() => { setChosen(new Set()); }}>Choose none</Button>
          </>
        )}
      </div>
      <ResourceView resource={dashboards} loading="Loading the library" failed="The dashboards could not be loaded">
        {() => (
          <ResourceView resource={questions} loading="Loading the library" failed="The questions could not be loaded">
            {() => rows.length === 0 ? (
              <EmptyState title={isSearching ? "Nothing found" : isTop ? "Nothing here yet" : "This folder is empty"}>
                {isSearching
                  ? "Nothing in this folder fits the search and the tags."
                  : canEdit
                    ? "Save a question or a dashboard here, or move some with the menu at the end of their line."
                    : "Nobody has put anything here that you may see."}
              </EmptyState>
            ) : (
              <ListTable label={title} items={rows.flatMap((group) => group.items)} groups={rows.length > 1 ? rows : undefined} keyOf={keyOf} columns={columns} edge />
            )}
          </ResourceView>
        )}
      </ResourceView>
      {!wide && canEdit && selected.length === 0 && found.length > 0 && <p className={styles.hint}>Choose several to move them together.</p>}
      {dialogs}
      {folderAction !== undefined && (
        <FolderDialogs {...folderAction} onClose={() => { setFolderAction({ ...folderAction, open: false }); }} onLeave={(id) => { void navigate(addressOfFolder(id), { replace: true }); }} />
      )}
    </>
  );
}

const addressOfFolder = (id: string) => (id === topFolder ? "/library" : `/library?folder=${id}`);

function FolderName({ folder, canDrop }: { folder: Folder; canDrop: boolean }) {
  return (
    <span className={styles.folder} {...useDropTarget(folder.id, canDrop)}>
      <RowName icon="folder"><Link to={addressOfFolder(folder.id)}>{folder.name}</Link></RowName>
    </span>
  );
}

function FolderCrumb({ folder, canDrop }: { folder: Folder; canDrop: boolean }) {
  return <><Link to={addressOfFolder(folder.id)} {...useDropTarget(folder.id, canDrop)}>{folder.name}</Link><span aria-hidden="true">/</span></>;
}
