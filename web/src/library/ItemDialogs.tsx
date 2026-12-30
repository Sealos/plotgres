import { useEffect, useState } from "react";

import { describeError, toApiError, toFormErrors } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { ArchiveNote } from "../app/ArchiveNote";
import { DeleteDialog } from "../app/DeleteDialog";
import { FolderField } from "../app/FolderField";
import { noteFolder, personalFolder } from "../app/folders";
import type { ItemAction } from "./ItemActions";
import { useFolders, useLibrary, withoutQuestion } from "../app/library";
import { type Chosen, kindOf, nameOf, referTo, useMove, useReloadLibrary } from "../app/moving";
import { Dependents } from "../app/Dependents";
import { useUndoDelete } from "../app/restoring";
import { ResourceView } from "../app/ResourceView";
import { dashboardDraftName } from "../dashboards/draft";
import { eventsOnDashboards, LostEvents, lostIn, type SeenEvents } from "../app/lost";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { CopyForm } from "./CopyForm";
import { Details } from "./Details";
import { Button, Checkbox, Dialog, Form, type FormErrors, LoadingState, Select, useToast } from "../ui";

interface ItemDialogsProps {
  action: ItemAction;
  items: readonly Chosen[];
  open: boolean;
  onChanged?: (() => void) | undefined;
  onClose: () => void;
}

/** The dialogs of ItemActions. */
export function ItemDialogs({ action, items, open, onChanged, onClose }: ItemDialogsProps) {
  const { user } = useSession();
  const [first] = items;
  return (
    <>
      <Dialog open={open && action === "copy"} title={`Copy ${nameOf(items)}`} onClose={onClose}>
        {first !== undefined && <CopyForm item={first} onClose={onClose} />}
      </Dialog>
      <Dialog open={open && action === "move"} title={`Move ${nameOf(items)}`} onClose={onClose}>
        <MoveForm items={items} onChanged={onChanged} onClose={onClose} />
      </Dialog>
      <Dialog open={open && action === "transfer"} title={`Give ${nameOf(items)} to someone else`} onClose={onClose}>
        <TransferForm items={items} onChanged={onChanged} onClose={onClose} />
      </Dialog>
      <Dialog open={open && action === "details"} title={nameOf(items)} onClose={onClose}>
        {first !== undefined && <Details item={first} onClose={onClose} />}
      </Dialog>
      <ArchiveItems items={items} open={open && action === "delete"} onChanged={onChanged} onClose={onClose} />
      <DeleteDialog
        kind={kindOf(items)}
        item={open && action === "delete-for-good" ? { path: "/api/library/delete", name: nameOf(items) } : undefined}
        body={{ items: items.map(referTo) }}
        onClose={onClose}
        done={items.length === 1 ? "was deleted permanently." : "were deleted permanently."}
        onDeleted={() => {
          for (const { kind, id } of items) {
            writeDraft(user.id, kind === "question" ? id : dashboardDraftName(id), undefined);
          }
          onChanged?.();
        }}
      >
        <p>{describeLoss(items)}</p>
      </DeleteDialog>
    </>
  );
}

/** What goes with the items when they are deleted permanently. */
function describeLoss(items: readonly Chosen[]): string {
  const questions = items.filter(({ kind }) => kind === "question").length;
  return [
    "This cannot be undone.",
    ...(questions === 1
      ? [
          "Cards of the question stay on their dashboards, and say that it is gone. Its schedule and all alerts on it are deleted too.",
        ]
      : []),
    ...(questions > 1
      ? [
          "Cards of the questions stay on their dashboards, and say that they are gone. Their schedules and all alerts on them are deleted too.",
        ]
      : []),
    ...(items.length - questions === 1 ? ["The reports and the public links of the dashboard are deleted too."] : []),
    ...(items.length - questions > 1 ? ["The reports and the public links of the dashboards are deleted too."] : []),
  ].join(" ");
}

/** The folder in which all items are, or undefined. The personal folder of somebody else is none of this person. */
function placeOf(items: readonly Chosen[], userId: string): string | undefined {
  const [place, ...others] = new Set(
    items.map(({ folder_id, owner }) => (folder_id === personalFolder && owner.id !== userId ? undefined : folder_id)),
  );
  return others.length === 0 ? place : undefined;
}

function MoveForm({ items, onChanged, onClose }: Omit<ItemDialogsProps, "action" | "open">) {
  const { user } = useSession();
  const move = useMove();
  const places = useFolders();
  const current = placeOf(items, user.id);
  /** Where they are now, if that is one place. */
  const start = current === personalFolder || places.folders.some(({ id }) => id === current) ? current : undefined;
  const [chosen, setChosen] = useState<string>();
  const folder = chosen ?? start ?? "";
  /** An administrator can take what belongs to others into their own personal folder. */
  const along = useTransferPreview(items, folder === personalFolder ? user.id : undefined);
  const { api } = useSession();
  /** What visitors see on the dashboards now. */
  const [shown, setShown] = useState<SeenEvents>([]);
  useEffect(() => {
    let isGone = false;
    void eventsOnDashboards(api, items).then((events) => {
      if (!isGone) {
        setShown(events);
      }
    });
    return () => {
      isGone = true;
    };
  }, [api, items]);
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  /** A dashboard has questions that are still private. */
  const [hasPrivate, setHasPrivate] = useState(false);
  async function submit(values: FormData) {
    setPending(true);
    try {
      await move(items, folder, values.has("questions"));
      noteFolder(user.id, folder);
      onChanged?.();
      onClose();
    } catch (error) {
      setHasPrivate((before) => before || toApiError(error).code === "private_question");
      setErrors(
        toFormErrors(error, {
          unknown_folder: "folder",
          on_shared_dashboard: "folder",
          private_to_others: "folder",
          not_owner: "folder",
        }),
      );
      setPending(false);
    }
  }
  return (
    <Form
      pending={pending}
      errors={errors}
      onSubmit={(values) => {
        void submit(values);
      }}
    >
      <FolderField places={places} value={folder} onChange={setChosen} />
      {folder === personalFolder && items.some(({ kind }) => kind === "dashboard") && (
        <p>
          In your personal folder, only your own reports of a dashboard are still sent. Its public links stop at once,
          and work again when you share it.
        </p>
      )}
      {folder !== "" &&
        folder !== personalFolder &&
        items.some(
          ({ kind, folder_id: from }) => kind === "dashboard" && (from ?? personalFolder) === personalFolder,
        ) && (
          <p>
            If someone made a public link to it or a report of it before it was private, that works again too. Share in
            the dashboard says whether it is public.
          </p>
        )}
      {folder !== "" && folder !== start && <LostEvents events={lostIn(places.folders, shown, folder)} />}
      <GoesAlong {...along} />
      {hasPrivate && <Checkbox name="questions" label="Move its private questions too" />}
      <div>
        <Button
          type="submit"
          variant="primary"
          pending={pending}
          disabled={!places.isLoaded || folder === "" || folder === start || along.preview === undefined}
        >
          Move
        </Button>{" "}
        <Button variant="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </Form>
  );
}

/** What happens to the private questions on private dashboards. */
interface TransferPreview {
  moved: readonly Named[];
  copied: readonly Named[];
  /** What stays with the person who made it. */
  reports: readonly Named[];
  alerts: readonly Named[];
  public_links: number;
  embeds?: number;
}

const nothing: TransferPreview = { moved: [], copied: [], reports: [], alerts: [], public_links: 0 };

/** Asks the server what goes along with the items to a new owner, and what does not. */
function useTransferPreview(items: readonly Chosen[], ownerId: string | undefined) {
  const { api } = useSession();
  const [attempt, setAttempt] = useState(0);
  const [preview, setPreview] = useState<TransferPreview>();
  const [error, setError] = useState<string>();
  const isNeeded = ownerId !== undefined && items.some(({ owner }) => owner.id !== ownerId);
  useEffect(() => {
    if (!isNeeded) {
      return;
    }
    const request = new AbortController();
    api
      .request<TransferPreview>("/api/library/transfer/preview", {
        method: "POST",
        body: { items: items.map(referTo) },
        signal: request.signal,
      })
      .then(setPreview, (failure: unknown) => {
        if (!request.signal.aborted) {
          setError(describeError(failure));
        }
      });
    return () => {
      request.abort();
    };
  }, [api, items, isNeeded, attempt]);
  return {
    preview: isNeeded ? preview : nothing,
    error,
    retry: () => {
      setError(undefined);
      setAttempt((count) => count + 1);
    },
  };
}

const namesOf = (questions: readonly Named[]) => questions.map(({ name }) => name).join(", ");

function GoesAlong({ preview, error, retry }: ReturnType<typeof useTransferPreview>) {
  if (error !== undefined) {
    return (
      <div role="alert">
        <p>Plotgres could not find out what else moves to the new owner. {error}</p>
        <Button onClick={retry}>Try again</Button>
      </div>
    );
  }
  if (preview === undefined) {
    return <LoadingState>Checking what else moves to the new owner</LoadingState>;
  }
  const { moved, copied, reports, alerts, public_links: links, embeds = 0 } = preview;
  const staying = [
    ...(reports.length > 0 ? [`reports (${namesOf(reports)})`] : []),
    ...(alerts.length > 0 ? [`alerts (${namesOf(alerts)})`] : []),
    ...(links > 0 ? [links === 1 ? "1 public link" : `${String(links)} public links`] : []),
    ...(embeds > 0 ? ["what other sites show"] : []),
  ];
  return (
    <>
      {moved.length > 0 && (
        <p>
          {moved.length === 1 ? "This private question moves" : "These private questions move"} too: {namesOf(moved)}.
        </p>
      )}
      {copied.length > 0 && (
        <p>
          The new owner gets{" "}
          {copied.length === 1 ? "a copy of this private question" : "copies of these private questions"}, because
          another private dashboard, a schedule or an alert of the current owner needs{" "}
          {copied.length === 1 ? "it" : "them"}: {namesOf(copied)}.
        </p>
      )}
      {staying.length > 0 && (
        <p>
          These stay with the people who created them, and stop when those people cannot see it any more:{" "}
          {staying.join(", ")}.
        </p>
      )}
    </>
  );
}

function TransferForm({ items, onChanged, onClose }: Omit<ItemDialogsProps, "action" | "open">) {
  const { api, user } = useSession();
  const [owner, setOwner] = useState(user.id);
  const along = useTransferPreview(items, owner);
  const owners = useResource<{ owners: readonly Named[] }>("/api/library/owners");
  const reload = useReloadLibrary();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  async function submit(people: readonly Named[]) {
    setPending(true);
    try {
      await api.request("/api/library/transfer", {
        method: "POST",
        body: { items: items.map(referTo), owner_id: owner, with_questions: true },
      });
      toast(
        "success",
        `${nameOf(items)} ${items.length === 1 ? "belongs" : "belong"} to ${people.find(({ id }) => id === owner)?.name ?? "someone else"} now.`,
      );
      reload();
      onChanged?.();
      onClose();
    } catch (error) {
      setErrors(toFormErrors(error, { invalid_owner: "owner", owner_without_access: "owner", not_owner: "owner" }));
      setPending(false);
    }
  }
  return (
    <ResourceView resource={owners} loading="Loading the people" failed="The people could not be loaded">
      {({ owners: people }) => (
        <Form
          pending={pending}
          errors={errors}
          onSubmit={() => {
            void submit(people);
          }}
        >
          <Select
            name="owner"
            label="New owner"
            value={owner}
            onChange={({ target }) => {
              setOwner(target.value);
            }}
            options={people.map(({ id, name }) => ({ value: id, label: id === user.id ? `${name} (you)` : name }))}
            hint="What is private goes to the personal folder of the new owner. Everything else stays where it is."
          />
          <GoesAlong {...along} />
          <div>
            <Button type="submit" variant="primary" pending={pending} disabled={along.preview === undefined}>
              Change the owner
            </Button>{" "}
            <Button variant="quiet" onClick={onClose}>
              Cancel
            </Button>
          </div>
        </Form>
      )}
    </ResourceView>
  );
}

/** What is deleted goes to the archive first. */
function ArchiveItems({ items, open, onChanged, onClose }: Omit<ItemDialogsProps, "action">) {
  const library = useLibrary();
  const reload = useReloadLibrary();
  const [first] = items;
  const undo = useUndoDelete();
  const questions = items.filter(({ kind }) => kind === "question");
  const isOne = items.length === 1 && first !== undefined;
  return (
    <DeleteDialog
      kind={kindOf(items)}
      item={
        open
          ? { path: isOne ? `/api/${first.kind}s/${first.id}` : "/api/library/archive", name: nameOf(items) }
          : undefined
      }
      body={isOne ? undefined : { items: items.map(referTo) }}
      done={isOne ? "is in the archive now." : "are in the archive now."}
      onClose={onClose}
      onDeleted={() => {
        // Unsaved changes stay, for when they come back.
        for (const { id } of questions) {
          withoutQuestion(library?.questions, id);
        }
        reload();
        onChanged?.();
      }}
      onUndo={() => {
        undo(items, onChanged);
      }}
    >
      <ArchiveNote questions={questions.length} dashboards={items.length - questions.length} />
      {open && <Dependents items={items} />}
    </DeleteDialog>
  );
}
