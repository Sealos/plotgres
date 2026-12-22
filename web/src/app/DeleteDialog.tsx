import { type ReactNode, useState } from "react";

import { describeError } from "../api/failures";
import { useSession } from "../session/session";
import { ConfirmDialog, useToast } from "../ui";

interface DeleteDialogProps {
  /** What to delete, or undefined while the dialog is closed. */
  item: { path: string; name: string } | undefined;
  /** What it is, such as "question". */
  kind: string;
  onClose: () => void;
  onDeleted: () => void;
  /** What happens to other things. */
  children: ReactNode;
}

export function DeleteDialog({ item, kind, onClose, onDeleted, children }: DeleteDialogProps) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  const close = () => {
    setError(undefined);
    onClose();
  };

  async function remove() {
    if (item === undefined) {
      return;
    }
    setPending(true);
    try {
      await api.request(item.path, { method: "DELETE" });
      close();
      toast("success", `${item.name} was deleted.`);
      onDeleted();
    } catch (failure) {
      setError(describeError(failure));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConfirmDialog
      open={item !== undefined}
      danger
      title={`Delete ${item?.name ?? kind}?`}
      confirmLabel={`Delete ${kind}`}
      pending={pending}
      error={error}
      onCancel={close}
      onConfirm={() => { void remove(); }}
    >
      {children}
    </ConfirmDialog>
  );
}
