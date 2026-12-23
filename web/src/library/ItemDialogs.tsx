import { useState } from "react";

import { toFormErrors } from "../api/failures";
import { DeleteDialog } from "../app/DeleteDialog";
import { FolderField } from "../app/FolderField";
import { noteFolder } from "../app/folders";
import type { ItemAction } from "../app/ItemActions";
import { isQuestion, type LibraryItem, useLibrary, withoutQuestion } from "../app/library";
import { countOf, referTo, useMove, useReloadLibrary } from "../app/moving";
import { dashboardDraftName } from "../dashboards/draft";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { Button, Dialog, Form, type FormErrors, textOf } from "../ui";

interface ItemDialogsProps {
  action: ItemAction;
  items: readonly LibraryItem[];
  open: boolean;
  onClose: () => void;
}

const nameOf = (items: readonly LibraryItem[]) => (items.length === 1 ? (items[0]?.name ?? "") : countOf(items.length));

/** The dialogs of ItemActions. */
export function ItemDialogs({ action, items, open, onClose }: ItemDialogsProps) {
  const [first] = items;
  return (
    <>
      <Dialog open={open && action === "move"} title={`Move ${nameOf(items)}`} onClose={onClose}><MoveForm items={items} onClose={onClose} /></Dialog>
      {first !== undefined && <DeleteItem item={first} open={open && action === "delete"} onClose={onClose} />}
    </>
  );
}

function MoveForm({ items, onClose }: Omit<ItemDialogsProps, "action" | "open">) {
  const { user } = useSession();
  const move = useMove();
  const [pending, setPending] = useState(false);
  const [errors, setErrors] = useState<FormErrors>();
  async function submit(values: FormData) {
    const folder = textOf(values, "folder");
    setPending(true);
    try {
      await move(items.map(referTo), folder);
      noteFolder(user.id, folder);
      onClose();
    } catch (error) {
      setErrors(toFormErrors(error, { unknown_folder: "folder" }));
      setPending(false);
    }
  }
  return (
    <Form pending={pending} errors={errors} onSubmit={(values) => { void submit(values); }}>
      <FolderField />
      <div>
        <Button type="submit" variant="primary" pending={pending}>Move</Button>{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}

function DeleteItem({ item, open, onClose }: { item: LibraryItem; open: boolean; onClose: () => void }) {
  const { user } = useSession();
  const library = useLibrary();
  const reload = useReloadLibrary();
  const kind = isQuestion(item) ? "question" : "dashboard";
  return (
    <DeleteDialog
      kind={kind}
      item={open ? { path: `/api/${kind}s/${item.id}`, name: item.name } : undefined}
      onClose={onClose}
      onDeleted={() => {
        writeDraft(user.id, isQuestion(item) ? item.id : dashboardDraftName(item.id), undefined);
        if (isQuestion(item)) {
          withoutQuestion(library?.questions, item.id);
        }
        reload();
      }}
    >
      <p>
        {isQuestion(item)
          ? "Its cards on dashboards will say that the question is gone. This cannot be undone."
          : "Its questions stay. The arrangement and its texts are lost, which cannot be undone."}
      </p>
    </DeleteDialog>
  );
}
