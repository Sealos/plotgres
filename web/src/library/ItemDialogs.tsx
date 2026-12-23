import { useState } from "react";

import { toApiError, toFormErrors } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { DeleteDialog } from "../app/DeleteDialog";
import { FolderField } from "../app/FolderField";
import { noteFolder } from "../app/folders";
import type { ItemAction } from "../app/ItemActions";
import { useLibrary, withoutQuestion } from "../app/library";
import { type Chosen, countOf, referTo, useMove, useReloadLibrary } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { dashboardDraftName } from "../dashboards/draft";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { Button, Checkbox, Dialog, Form, type FormErrors, Select, textOf, useToast } from "../ui";

interface ItemDialogsProps {
  action: ItemAction;
  items: readonly Chosen[];
  open: boolean;
  onChanged?: (() => void) | undefined;
  onClose: () => void;
}

const nameOf = (items: readonly Chosen[]) => (items.length === 1 ? (items[0]?.name ?? "") : countOf(items.length));

/** The dialogs of ItemActions. */
export function ItemDialogs({ action, items, open, onChanged, onClose }: ItemDialogsProps) {
  const [first] = items;
  return (
    <>
      <Dialog open={open && action === "move"} title={`Move ${nameOf(items)}`} onClose={onClose}><MoveForm items={items} onChanged={onChanged} onClose={onClose} /></Dialog>
      <Dialog open={open && action === "transfer"} title={`Give ${nameOf(items)} to someone else`} onClose={onClose}><TransferForm items={items} onChanged={onChanged} onClose={onClose} /></Dialog>
      {first !== undefined && <DeleteItem item={first} open={open && action === "delete"} onClose={onClose} />}
    </>
  );
}

function MoveForm({ items, onChanged, onClose }: Omit<ItemDialogsProps, "action" | "open">) {
  const { user } = useSession();
  const move = useMove();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  /** A dashboard has questions that are still private. */
  const [hasPrivate, setHasPrivate] = useState(false);
  async function submit(values: FormData) {
    const folder = textOf(values, "folder");
    setPending(true);
    try {
      await move(items, folder, values.has("questions"));
      noteFolder(user.id, folder);
      onChanged?.();
      onClose();
    } catch (error) {
      setHasPrivate((before) => before || toApiError(error).code === "private_question");
      setErrors(toFormErrors(error, { unknown_folder: "folder", on_shared_dashboard: "folder", private_to_others: "folder", not_owner: "folder" }));
      setPending(false);
    }
  }
  return (
    <Form pending={pending} errors={errors} onSubmit={(values) => { void submit(values); }}>
      <FolderField />
      {hasPrivate && <Checkbox name="questions" label="Move its private questions too" />}
      <div>
        <Button type="submit" variant="primary" pending={pending}>Move</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}

function TransferForm({ items, onChanged, onClose }: Omit<ItemDialogsProps, "action" | "open">) {
  const { api, user } = useSession();
  const owners = useResource<{ owners: readonly Named[] }>("/api/library/owners");
  const reload = useReloadLibrary();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  async function submit(values: FormData, people: readonly Named[]) {
    const owner = textOf(values, "owner");
    setPending(true);
    try {
      await api.request("/api/library/transfer", { method: "POST", body: { items: items.map(referTo), owner_id: owner, with_questions: true } });
      toast("success", `${nameOf(items)} ${items.length === 1 ? "belongs" : "belong"} to ${people.find(({ id }) => id === owner)?.name ?? "someone else"} now.`);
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
        <Form pending={pending} errors={errors} onSubmit={(values) => { void submit(values, people); }}>
          <Select
            name="owner"
            label="New owner"
            defaultValue={user.id}
            options={people.map(({ id, name }) => ({ value: id, label: id === user.id ? `${name} (you)` : name }))}
            hint="What is private goes to the personal folder of the new owner, with the private questions of a dashboard. Everything else stays where it is."
          />
          <div>
            <Button type="submit" variant="primary" pending={pending}>Change the owner</Button>{" "}
            <Button variant="quiet" onClick={onClose}>Cancel</Button>
          </div>
        </Form>
      )}
    </ResourceView>
  );
}

function DeleteItem({ item, open, onClose }: { item: Chosen; open: boolean; onClose: () => void }) {
  const { user } = useSession();
  const library = useLibrary();
  const reload = useReloadLibrary();
  const { kind } = item;
  return (
    <DeleteDialog
      kind={kind}
      item={open ? { path: `/api/${kind}s/${item.id}`, name: item.name } : undefined}
      onClose={onClose}
      onDeleted={() => {
        writeDraft(user.id, item.kind === "question" ? item.id : dashboardDraftName(item.id), undefined);
        if (item.kind === "question") {
          withoutQuestion(library?.questions, item.id);
        }
        reload();
      }}
    >
      <p>
        {item.kind === "question"
          ? "Its cards on dashboards will say that the question is gone. This cannot be undone."
          : "Its questions stay. The arrangement and its texts are lost, which cannot be undone."}
      </p>
    </DeleteDialog>
  );
}
