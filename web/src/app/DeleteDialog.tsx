import { type ReactNode, useRef, useState } from "react";

import { describeError } from "../api/failures";
import { useSession } from "../session/session";
import { ConfirmDialog, useToast } from "../ui";

interface DeleteDialogProps {
  /** What to delete, or undefined while the dialog is closed. */
  item: { path: string; name: string } | undefined;
  /** Sent with POST in place of DELETE, for something else than one address. */
  body?: object | undefined;
  /** What it is, such as "question". */
  kind: string;
  /** What a message says about it afterwards. */
  done?: string;
  onClose: () => void;
  onDeleted: () => void;
  /** Brings it back, from the message that says that it is gone. */
  onUndo?: () => void;
  /** What happens to other things. */
  children: ReactNode;
}

export function DeleteDialog({
  item,
  body,
  kind,
  done = "was deleted.",
  onClose,
  onDeleted,
  onUndo,
  children,
}: DeleteDialogProps) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  /** What the open dialog waits for. Closing it does not stop the server, but its answer is no longer about the dialog. */
  const running = useRef<symbol>(undefined);

  const close = () => {
    running.current = undefined;
    setPending(false);
    setError(undefined);
    onClose();
  };

  async function remove() {
    if (item === undefined) {
      return;
    }
    const attempt = Symbol("deletion");
    const isCurrent = () => running.current === attempt;
    running.current = attempt;
    setPending(true);
    try {
      await api.request(item.path, body === undefined ? { method: "DELETE" } : { method: "POST", body });
      if (isCurrent()) {
        close();
      }
      toast("success", `${item.name} ${done}`, { action: onUndo && { label: "Undo", onSelect: onUndo } });
      onDeleted();
    } catch (failure) {
      if (isCurrent()) {
        setError(describeError(failure));
        setPending(false);
      }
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
      onConfirm={() => {
        void remove();
      }}
    >
      {children}
    </ConfirmDialog>
  );
}
