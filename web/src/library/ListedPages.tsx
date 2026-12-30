import { type ReactNode, useState } from "react";
import { Link } from "react-router";

import { describeError, toApiError } from "../api/failures";
import type { Named } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { type Act, useItemActions } from "./ItemActions";
import { type Chosen, countOf, nameOf } from "../app/moving";
import { type PrivateChoice, useRestore } from "../app/restoring";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { useListSearch } from "../app/useListSearch";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, ConfirmDialog, EmptyState, type ListColumn, ListTable, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import choiceStyles from "./FolderDialogs.module.css";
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
  const found = (items.data?.items ?? []).filter(({ name, owner, connection }) =>
    matches(search, name, owner.name, connection?.name ?? ""),
  );
  const selected = found.filter(({ id }) => chosen.has(id));
  return (
    <>
      <PageHeader title={title}>
        <SearchField label={`Search ${title.toLowerCase()}`} value={search} onChange={setSearch} />
      </PageHeader>
      <p className={styles.note}>{note}</p>
      <div className={styles.chosen}>
        <span role="status">{selected.length > 0 && `${countOf(selected.length)} selected`}</span>
        {selected.length > 0 && buttons(selected)}
        {selected.length < found.length && (
          <Button
            variant="quiet"
            onClick={() => {
              setChosen(new Set(found.map(({ id }) => id)));
            }}
          >
            Select all
          </Button>
        )}
        {selected.length > 0 && (
          <Button
            variant="quiet"
            onClick={() => {
              setChosen(new Set());
            }}
          >
            Clear selection
          </Button>
        )}
      </div>
      <ResourceView resource={items} loading="Loading the list" failed="The list could not be loaded">
        {() =>
          found.length === 0 ? (
            <EmptyState title={search === "" ? "Nothing here" : "Nothing found"}>
              {search === "" ? empty : "Nothing here fits the search."}
            </EmptyState>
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
                        onChange={() => {
                          setChosen(
                            new Set(chosen.has(id) ? [...chosen].filter((other) => other !== id) : [...chosen, id]),
                          );
                        }}
                      />
                      <RowName icon={kind === "dashboard" ? "dashboards" : "questions"}>
                        {canOpen ? <Link to={`/${kind}s/${id}`}>{name}</Link> : name}
                      </RowName>
                    </span>
                  ),
                },
                {
                  header: "Kind",
                  cell: ({ connection }) => (connection === null ? "Dashboard" : `Question on ${connection.name}`),
                  wideOnly: true,
                },
                ...columns,
              ]}
            />
          )
        }
      </ResourceView>
      {dialogs}
    </>
  );
}

const owner: ListColumn<ListedItem> = { header: "Owner", cell: (item) => item.owner.name };

const transfer = (act: Act, selected: readonly ListedItem[]) => (
  <>
    <Button
      icon="user"
      onClick={() => {
        act("transfer", selected);
      }}
    >
      Change the owner
    </Button>
    <Button
      icon="folder"
      onClick={() => {
        act("move", selected);
      }}
    >
      Move to a folder
    </Button>
  </>
);

/** For administrators: what is in the personal folders of others, for when someone leaves. */
export function OthersPage() {
  const items = useResource<{ items: readonly ListedItem[] }>("/api/library/private");
  const { act, dialogs } = useItemActions(items.reload);
  return (
    <ListedPage
      title="Private to others"
      note="Items in other people's personal folders. When someone leaves, take them over or give them to a colleague."
      empty="Nobody else has private items."
      items={items}
      canOpen
      buttons={(selected) => transfer(act, selected)}
      columns={[
        owner,
        { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
      ]}
      dialogs={dialogs}
    />
  );
}

/** What was deleted and can come back. */
export function ArchivePage() {
  const { user } = useSession();
  const items = useResource<{ items: readonly ListedItem[] }>("/api/library/archive");
  const { act, dialogs } = useItemActions(items.reload);
  const bringBack = useRestore();
  const toast = useToast();
  /** What cannot come back until the person decides about its private questions, and why. */
  const [asked, setAsked] = useState<{ items: readonly ListedItem[]; reason: string }>();
  const sendRestore = async (selected: readonly ListedItem[], choice?: PrivateChoice) => {
    await bringBack(selected, choice);
    items.reload();
  };
  const restore = async (selected: readonly ListedItem[]) => {
    try {
      await sendRestore(selected);
    } catch (error) {
      const { code, message } = toApiError(error);
      if (code === "restored_question_private") {
        setAsked({ items: selected, reason: message });
      } else {
        toast("error", `Nothing was restored. ${describeError(error)}`);
      }
    }
  };
  return (
    <ListedPage
      title="Archive"
      note="Deleted items that you can restore. They go back to where they were, with their cards, schedules, alerts and reports. Public links to a dashboard work again too, for everyone who has them."
      empty="Nothing was deleted."
      items={items}
      canOpen={false}
      buttons={(selected) => (
        <>
          <Button
            icon="refresh"
            onClick={() => {
              void restore(selected);
            }}
          >
            Restore
          </Button>
          {selected.every((item) => item.owner.id === user.id || user.role === "administrator") && (
            <Button
              onClick={() => {
                act("delete-for-good", selected);
              }}
            >
              Delete permanently
            </Button>
          )}
        </>
      )}
      columns={[
        owner,
        {
          header: "Deleted",
          cell: ({ archived_at, archived_by }) =>
            archived_at !== undefined && (
              <>
                <TimeAgo time={archived_at} />
                {` by ${archived_by?.name ?? ""}`}
              </>
            ),
          wideOnly: true,
        },
        {
          header: "Actions",
          headerHidden: true,
          cell: (item) => (
            <Button
              icon="refresh"
              aria-label={`Restore ${item.name}`}
              onClick={() => {
                void restore([item]);
              }}
            >
              Restore
            </Button>
          ),
        },
      ]}
      dialogs={
        <>
          {dialogs}
          {asked !== undefined && (
            <RestoreDialog
              name={nameOf(asked.items)}
              isOne={asked.items.length === 1}
              reason={asked.reason}
              onRestore={(choice) => sendRestore(asked.items, choice)}
              onClose={() => {
                setAsked(undefined);
              }}
            />
          )}
        </>
      }
    />
  );
}

function RestoreDialog({
  name,
  isOne,
  reason,
  onRestore,
  onClose,
}: {
  name: string;
  isOne: boolean;
  reason: string;
  onRestore: (choice: PrivateChoice) => Promise<void>;
  onClose: () => void;
}) {
  const [choice, setChoice] = useState<PrivateChoice>("remove");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  async function restore() {
    setPending(true);
    try {
      await onRestore(choice);
      onClose();
    } catch (failure) {
      setError(describeError(failure));
      setPending(false);
    }
  }
  return (
    <ConfirmDialog
      open
      title={`Restore ${name}?`}
      confirmLabel="Restore"
      pending={pending}
      error={error}
      onCancel={onClose}
      onConfirm={() => {
        void restore();
      }}
    >
      <p>{reason}</p>
      <fieldset className={choiceStyles.choice}>
        <legend>What happens to what is private?</legend>
        <label>
          <input
            type="radio"
            name="private"
            checked={choice === "remove"}
            onChange={() => {
              setChoice("remove");
            }}
          />
          <span>
            {isOne
              ? "Keep it private, and take it off the shared dashboard"
              : "Keep them private, and take them off the shared dashboards"}
          </span>
        </label>
        <label>
          <input
            type="radio"
            name="private"
            checked={choice === "share"}
            onChange={() => {
              setChoice("share");
            }}
          />
          <span>
            {isOne ? "Share it, in the folder of the dashboard" : "Share them, each in the folder of its dashboard"}
          </span>
        </label>
      </fieldset>
      {choice === "share" && <p>If the dashboard has a public link, everyone who has it sees the results too.</p>}
    </ConfirmDialog>
  );
}
