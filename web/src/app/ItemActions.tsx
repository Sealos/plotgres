import { lazy, type ReactNode, Suspense, useState } from "react";

import { canEdit } from "../connections/access";
import { useSession } from "../session/session";
import type { Role } from "../shell/navigation";
import { IconButton, Menu, MenuItem } from "../ui";
import { isQuestion, type LibraryItem } from "./library";
import { type Chosen, chosenFrom } from "./moving";

// Few visits need one of them.
const ItemDialogs = lazy(async () => ({ default: (await import("../library/ItemDialogs")).ItemDialogs }));

export type ItemAction = "move" | "transfer" | "delete";

export type Act = (action: ItemAction, items: readonly Chosen[]) => void;

/** Whether somebody may change something in the library. Only a courtesy: the server decides. */
export const mayChange = (item: LibraryItem, role: Role) => role !== "viewer" && (!isQuestion(item) || canEdit(item.kind, item.access));

/**
 * What can be done with questions and dashboards in a list, and the dialogs for it, which the page has to show.
 * The lists of the shell are loaded again after a change. `onChanged` is for a list of the page itself.
 */
export function useItemActions(onChanged?: () => void): { act: Act; dialogs: ReactNode } {
  // They stay after the first use, because a message can stand in a dialog that closes.
  const [last, setLast] = useState<{ action: ItemAction; items: readonly Chosen[]; open: boolean }>();
  return {
    act: (action, items) => { setLast({ action, items, open: true }); },
    dialogs: last !== undefined && <Suspense><ItemDialogs {...last} onChanged={onChanged} onClose={() => { setLast({ ...last, open: false }); }} /></Suspense>,
  };
}

export function ItemMenu({ item, onAct }: { item: LibraryItem; onAct: Act }) {
  const { user } = useSession();
  const label = `Actions for ${item.name}`;
  const start = (action: ItemAction) => () => { onAct(action, [chosenFrom(item)]); };
  return (
    <Menu label={label} trigger={(props) => <IconButton {...props} icon="more" label={label} />}>
      <MenuItem onSelect={start("move")}>Move to a folder</MenuItem>
      {(item.owner.id === user.id || user.role === "administrator") && <MenuItem onSelect={start("transfer")}>Give to someone else</MenuItem>}
      <MenuItem danger onSelect={start("delete")}>Delete</MenuItem>
    </Menu>
  );
}
