import { type ReactNode, useState } from "react";

import { describeError } from "../api/failures";
import type { ScheduleOwner, SchedulePause } from "../api/types";
import { DeleteDialog } from "../app/DeleteDialog";
import { useSession } from "../session/session";
import { Dialog, IconButton, Menu, MenuItem, useToast } from "../ui";
import { OwnerForm } from "./OwnerForm";

/** Something with an owner that runs on a schedule, and has its identifier. */
export interface Owned {
  id: string;
  name: string;
  owner: ScheduleOwner;
  paused: SchedulePause | null;
}

interface OwnedActionsProps {
  /** What it is, such as "alert". Its routes begin with the plural. */
  kind: string;
  /** What happens after it was started again, such as "is checked again." */
  again: string;
  /** What a deletion takes away. */
  lost: ReactNode;
  onChanged: () => void;
}

/** What can be done with something that has an owner: they pause it and delete it, and administrators also give it to someone else. */
export function useOwnedActions<Item extends Owned>({ kind, again, lost, onChanged }: OwnedActionsProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const [asked, setAsked] = useState<ReadonlySet<string>>(new Set());
  const [dialog, setDialog] = useState<{ kind: "delete" | "owner"; item: Item }>();
  const close = () => {
    setDialog(undefined);
  };
  const isAdministrator = user.role === "administrator";
  const pathOf = ({ id }: Item) => `/api/${kind}s/${id}`;

  const change = async ({ id, name }: Item, path: string, done: string, body?: object) => {
    setAsked((ids) => new Set(ids).add(id));
    try {
      await api.request(path, { method: "POST", ...(body === undefined ? {} : { body }) });
      toast("success", `${name} ${done}`);
    } catch (error) {
      toast("error", `${name} was not changed. ${describeError(error)}`);
    }
    setAsked((ids) => new Set([...ids].filter((each) => each !== id)));
    onChanged();
  };

  /** The menu of a line. `own` are the actions that only this kind has. */
  const menu = (item: Item, own: (isOwner: boolean) => ReactNode) => {
    const isOwner = item.owner.id === user.id;
    const path = pathOf(item);
    const pausePath = isAdministrator ? `/api/schedules/${item.id}` : path;
    // What an administrator paused, only an administrator starts again. What is about something in the archive waits for that.
    const mayStart = item.paused?.by !== "archive" && (isAdministrator || item.paused?.by !== "administrator");
    const mayTakeOver = isAdministrator && !isOwner && item.paused?.by === "owner";
    return (
      <Menu
        label={`Actions for ${item.name}`}
        trigger={(props) => (
          <IconButton {...props} icon="more" label={`Actions for ${item.name}`} pending={asked.has(item.id)} />
        )}
      >
        {own(isOwner)}
        {item.paused === null ? (
          <MenuItem
            onSelect={() => {
              void change(item, `${isOwner ? path : pausePath}/pause`, "is paused.");
            }}
          >
            Pause
          </MenuItem>
        ) : (
          mayStart && (
            <MenuItem
              onSelect={() => {
                void change(item, `${pausePath}/resume`, again);
              }}
            >
              Start again
            </MenuItem>
          )
        )}
        {mayTakeOver && (
          <MenuItem
            onSelect={() => {
              void change(item, `${pausePath}/pause`, "stays paused until an administrator starts it again.");
            }}
          >
            Keep the owner from starting it
          </MenuItem>
        )}
        {isAdministrator && (
          <MenuItem
            onSelect={() => {
              setDialog({ kind: "owner", item });
            }}
          >
            Give to someone else
          </MenuItem>
        )}
        <MenuItem
          danger
          onSelect={() => {
            setDialog({ kind: "delete", item });
          }}
        >
          Delete
        </MenuItem>
      </Menu>
    );
  };

  const dialogs = (
    <>
      <Dialog open={dialog?.kind === "owner"} title="Give to someone else" onClose={close}>
        {dialog !== undefined && (
          <OwnerForm
            schedule={{ id: dialog.item.id, title: dialog.item.name, owner: dialog.item.owner }}
            onClose={close}
            onDone={() => {
              close();
              onChanged();
            }}
          />
        )}
      </Dialog>
      <DeleteDialog
        kind={kind}
        item={dialog?.kind === "delete" ? { path: pathOf(dialog.item), name: dialog.item.name } : undefined}
        onClose={close}
        onDeleted={onChanged}
      >
        {lost}
      </DeleteDialog>
    </>
  );
  return { change, menu, dialogs, pathOf };
}
