import { type ReactNode, use, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import type { Folder } from "../api/types";
import { ActiveFilters, PhoneFilters } from "../app/ActiveFilters";
import { folderOptions, nameOfFolder, pathTo, personalFolder, topFolder } from "../app/folders";
import { ItemMenu, mayChange, useItemActions } from "./ItemActions";
import { readRecent, recentKey } from "../app/recent";
import { type LibraryView, viewNames, viewsFor } from "../app/views";
import {
  FacetsContext,
  fits,
  iconOf,
  isQuestion,
  type LibraryItem,
  pathOfItem,
  readFacets,
  useDashboards,
  useFolders,
  useQuestions,
} from "../app/library";
import { chosenFrom, countOf, startDrag } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { PrivateMark, RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { MoreItems } from "../app/MoreItems";
import { referencesOf, useFirst, usePages } from "../app/pages";
import { matches } from "../app/search";
import { Tags } from "../app/Tags";
import { TimeAgo } from "../app/TimeAgo";
import { useDropTarget } from "../app/useDropTarget";
import { useFound } from "../app/useFound";
import { useListSearch } from "../app/useListSearch";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem, Select, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { type FolderAction, FolderDialogs } from "./FolderDialogs";
import styles from "./LibraryPage.module.css";
import { ArchivePage, OthersPage } from "./ListedPages";

type Row = { folder: Folder } | { item: LibraryItem };

const keyOf = (row: Row) => ("folder" in row ? row.folder.id : `${chosenFrom(row.item).kind} ${row.item.id}`);

const personal: Folder = { id: personalFolder, name: "Personal", parent_id: null };

/** Questions and dashboards together, folder by folder. */
export function LibraryPage() {
  const { user } = useSession();
  const [params] = useSearchParams();
  const view = viewsFor(user.role).find(({ id }) => id === params.get("view"))?.id;
  return view === "others" ? <OthersPage /> : view === "archive" ? <ArchivePage /> : <FolderPage view={view} />;
}

function FolderPage({ view }: { view: LibraryView | undefined }) {
  const { user } = useSession();
  const navigate = useNavigate();
  const wide = useWide();
  const dashboards = useDashboards();
  const questions = useQuestions();
  const { folders } = useFolders();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const [search, setSearch] = useListSearch();
  const isComplete = [useFirst("dashboards"), useFirst("questions")].every((list) => list.isComplete);
  const isLoaded = dashboards.data !== undefined && questions.data !== undefined;
  const byServer = useFound(isComplete ? search : "");
  const { act, dialogs } = useItemActions();
  const [folderAction, setFolderAction] = useState<{ action: FolderAction; folder: Folder; open: boolean }>();
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const [recent] = useState(() => readRecent(user.id));
  const canEdit = user.role !== "viewer";

  const isPersonal = facets.folder === personalFolder;
  const path = isPersonal ? [personal] : pathTo(folders, facets.folder ?? topFolder);
  const open = path.at(-1) ?? folders.find(({ id }) => id === topFolder);
  const isTop = open?.id === topFolder;
  const title = view !== undefined ? viewNames[view] : open === undefined || isTop ? "Library" : open.name;
  usePageTitle(title);

  const items: readonly LibraryItem[] = !isComplete
    ? []
    : [...(dashboards.data?.dashboards ?? []), ...(questions.data?.questions ?? [])].sort((a, b) =>
        a.name.localeCompare(b.name),
      );
  /** Whatever narrows the list looks into the folders inside too, and so do the views. */
  const isNarrowed = search !== "" || Object.keys(facets).some((name) => name !== "folder");
  const isSearching = isNarrowed || view !== undefined;
  /** At the top it looks everywhere, also into the personal folder, which is in no other. */
  const within = (item: LibraryItem) =>
    isTop && isNarrowed && item.folder_id === personalFolder ? personalFolder : (open?.id ?? topFolder);
  const placeOf = (item: LibraryItem) =>
    recent.indexOf(recentKey(isQuestion(item) ? "questions" : "dashboards", item.id));
  const isInView = (item: LibraryItem) =>
    view === "favourites"
      ? item.favourite === true
      : view === "mine"
        ? item.owner.id === user.id
        : view === "recent"
          ? placeOf(item) >= 0
          : true;
  // The server does the same with a library that is not loaded completely.
  const opened = view === "recent" ? referencesOf(recent) : undefined;
  const pages = usePages(
    isComplete || !isLoaded || opened?.length === 0
      ? undefined
      : {
          ...facets,
          ...(view === undefined && { folder: isTop && isNarrowed ? "" : (open?.id ?? topFolder) }),
          ...(opened !== undefined && { items: opened }),
          inside: isSearching,
          own: view === "mine",
          favourite: view === "favourites",
          search,
        },
  );
  const listed = isComplete || opened?.length === 0 ? { ...pages, items, onMore: undefined, onEnd: undefined } : pages;
  const found = !isComplete
    ? [...(pages.items ?? [])]
    : items.filter(
        (item) =>
          isInView(item) &&
          fits(item, view === undefined ? { ...facets, folder: within(item) } : facets, folders) &&
          (isSearching || open === undefined || item.folder_id === open.id) &&
          (matches(
            search,
            item.name,
            item.description,
            "connection" in item ? item.connection.name : "",
            ...item.tags,
          ) ||
            byServer.has(item.id)),
      );
  if (view === "recent") {
    found.sort((a, b) => placeOf(a) - placeOf(b));
  }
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
      cell: (row) =>
        "folder" in row ? (
          <FolderName folder={row.folder} canDrop={canEdit} />
        ) : (
          <span
            className={styles.item}
            onDragStart={(event) => {
              startDrag(event.dataTransfer, (selected.includes(row.item) ? selected : [row.item]).map(chosenFrom));
            }}
          >
            {canEdit && (
              <input
                type="checkbox"
                aria-label={`Choose ${row.item.name}`}
                disabled={!mayChange(row.item, user.role)}
                checked={selected.includes(row.item)}
                onChange={() => {
                  toggle(row.item);
                }}
              />
            )}
            <RowName
              icon={iconOf(row.item)}
              detail={isSearching ? nameOfFolder(folders, row.item.folder_id) : row.item.description}
            >
              <Link to={pathOfItem(row.item)}>{row.item.name}</Link>
              <PrivateMark item={row.item} />
            </RowName>
          </span>
        ),
    },
    { header: "Tags", cell: (row) => "item" in row && <Tags tags={row.item.tags} />, wideOnly: true, needs: 40 },
    {
      header: "Kind",
      cell: (row) =>
        "folder" in row ? "Folder" : isQuestion(row.item) ? `Question on ${row.item.connection.name}` : "Dashboard",
      wideOnly: true,
      needs: 40,
    },
    { header: "Last change", cell: (row) => "item" in row && <TimeAgo time={row.item.updated_at} />, wideOnly: true },
  ];
  columns.push({
    header: "Actions",
    headerHidden: true,
    cell: (row) => "item" in row && <ItemMenu item={row.item} onAct={act} />,
  });

  const rows: { title: string; items: readonly Row[] }[] = [
    { title: "Folders", items: inside.map((folder) => ({ folder })) },
    { title: "Questions and dashboards", items: found.map((item) => ({ item })) },
  ].filter((group) => group.items.length > 0);

  const menu: ReactNode = canEdit &&
    view === undefined &&
    open !== undefined &&
    !isPersonal &&
    (!isTop || user.role === "administrator") && (
      <Menu
        label="Library"
        trigger={(props) => (
          <IconButton {...props} icon="more" label={isTop ? "More for the library" : "More for this folder"} />
        )}
      >
        {!isTop && (
          <MenuItem
            onSelect={() => {
              setAction("rename");
            }}
          >
            Rename folder
          </MenuItem>
        )}
        {!isTop && (
          <MenuItem
            onSelect={() => {
              setAction("move");
            }}
          >
            Move folder
          </MenuItem>
        )}
        {user.role === "administrator" && (
          <MenuItem
            onSelect={() => {
              setAction("tags");
            }}
          >
            Rename or merge a tag
          </MenuItem>
        )}
        {user.role === "administrator" && (
          <MenuItem
            onSelect={() => {
              void navigate("/import");
            }}
          >
            Import from Metabase or Redash
          </MenuItem>
        )}
        {!isTop && (
          <MenuItem
            danger
            onSelect={() => {
              setAction("delete");
            }}
          >
            Delete folder
          </MenuItem>
        )}
      </Menu>
    );

  return (
    <>
      <PageHeader
        title={title}
        actions={
          canEdit &&
          view === undefined &&
          !isPersonal && (
            <>
              {
                <Button
                  icon="plus"
                  onClick={() => {
                    setAction("create");
                  }}
                >
                  New folder
                </Button>
              }
              {menu}
            </>
          )
        }
      >
        <SearchField label="Search the library" value={search} onChange={setSearch} />
      </PageHeader>
      {!wide && (
        <div className={styles.narrow}>
          <PlaceSelect folders={folders} />
          <PhoneFilters offered={use(FacetsContext)} folders={folders} withFolder={false} />
        </div>
      )}
      {isPersonal && view === undefined && (
        <p className={styles.note}>
          Only you and administrators can see what is here. Move something to a team folder to share it.
        </p>
      )}
      {path.length > 1 && view === undefined && (
        <nav aria-label="Folders above" className={styles.path}>
          {path.slice(0, -1).map((folder) => (
            <FolderCrumb key={folder.id} folder={folder} canDrop={canEdit} />
          ))}
          <span aria-current="true">{open?.name}</span>
        </nav>
      )}
      <ActiveFilters facets={facets} folders={folders} offered={use(FacetsContext)} withFolder={false} />
      <div role="status" className={styles.chosen} data-empty={selected.length === 0 || undefined}>
        {selected.length > 0 && (
          <>
            <span>{countOf(selected.length)} selected</span>
            <Button
              icon="folder"
              onClick={() => {
                act("move", selected.map(chosenFrom));
              }}
            >
              Move to a folder
            </Button>
            <Button
              onClick={() => {
                act("delete", selected.map(chosenFrom));
              }}
            >
              Delete
            </Button>
            <Button
              variant="quiet"
              onClick={() => {
                setChosen(new Set());
              }}
            >
              Clear selection
            </Button>
          </>
        )}
      </div>
      <ResourceView resource={dashboards} loading="Loading the library" failed="The dashboards could not be loaded">
        {() => (
          <ResourceView resource={questions} loading="Loading the library" failed="The questions could not be loaded">
            {() =>
              listed.items === undefined ? (
                <MoreItems list={listed} failed="The library could not be loaded" />
              ) : rows.length === 0 ? (
                <EmptyState
                  title={
                    view !== undefined && !isNarrowed
                      ? "Nothing here yet"
                      : isSearching
                        ? "Nothing found"
                        : isTop
                          ? "Nothing here yet"
                          : "This folder is empty"
                  }
                >
                  {view !== undefined && !isNarrowed
                    ? emptyViews[view]
                    : isSearching
                      ? "Nothing here fits the search and the filters."
                      : canEdit
                        ? "Save a question or a dashboard here, or move some here with the menu at the end of their row."
                        : "There is nothing here that you can see."}
                </EmptyState>
              ) : (
                <>
                  <ListTable
                    label={title}
                    items={rows.flatMap((group) => group.items)}
                    groups={rows.length > 1 ? rows : undefined}
                    keyOf={keyOf}
                    columns={columns}
                    edge
                    onEnd={listed.onEnd}
                  />
                  <MoreItems list={listed} failed="The library could not be loaded" />
                </>
              )
            }
          </ResourceView>
        )}
      </ResourceView>
      {!wide && canEdit && selected.length === 0 && found.length > 0 && (
        <p className={styles.hint}>Choose several to move them together.</p>
      )}
      {dialogs}
      {folderAction !== undefined && (
        <FolderDialogs
          {...folderAction}
          onClose={() => {
            setFolderAction({ ...folderAction, open: false });
          }}
          onLeave={(id) => {
            void navigate(addressOfFolder(id), { replace: true });
          }}
        />
      )}
    </>
  );
}

const emptyViews: Record<LibraryView, string> = {
  favourites: "To add something, use the menu at the end of its row. Only you see your favourites.",
  mine: "Nothing that belongs to you fits.",
  recent: "What you open in this browser appears here.",
  archive: "",
  others: "",
};

/** What stands beside the page if there is room. */
function PlaceSelect({ folders }: { folders: readonly Folder[] }) {
  const { user } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const views = viewsFor(user.role);
  const places = [
    ...(user.role === "viewer" ? [] : [{ value: personalFolder, label: "Personal" }]),
    ...folderOptions(folders),
  ];
  return (
    <Select
      name="place"
      label="Show"
      value={params.has("view") ? `view=${params.get("view") ?? ""}` : `folder=${params.get("folder") ?? topFolder}`}
      onChange={({ target: { value } }) => {
        void navigate(`/library?${value}`);
      }}
      options={[
        ...views.map(({ id, name }) => ({ value: `view=${id}`, label: name })),
        ...places.map(({ value, label }) => ({ value: `folder=${value}`, label })),
      ]}
    />
  );
}

const addressOfFolder = (id: string) => (id === topFolder ? "/library" : `/library?folder=${id}`);

function FolderName({ folder, canDrop }: { folder: Folder; canDrop: boolean }) {
  return (
    <span className={styles.folder} {...useDropTarget(folder.id, canDrop)}>
      <RowName icon="folder">
        <Link to={addressOfFolder(folder.id)}>{folder.name}</Link>
      </RowName>
    </span>
  );
}

function FolderCrumb({ folder, canDrop }: { folder: Folder; canDrop: boolean }) {
  return (
    <>
      <Link to={addressOfFolder(folder.id)} {...useDropTarget(folder.id, canDrop)}>
        {folder.name}
      </Link>
      <span aria-hidden="true">/</span>
    </>
  );
}
