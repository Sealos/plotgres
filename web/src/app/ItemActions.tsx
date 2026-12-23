import { lazy, type ReactNode, Suspense, useState } from "react";

import { canEdit } from "../connections/access";
import type { Role } from "../shell/navigation";
import { IconButton, Menu, MenuItem } from "../ui";
import { isQuestion, type LibraryItem } from "./library";

// Few visits need one of them.
const ItemDialogs = lazy(async () => ({ default: (await import("../library/ItemDialogs")).ItemDialogs }));

export type ItemAction = "move" | "delete";

export type Act = (action: ItemAction, items: readonly LibraryItem[]) => void;

/** Whether somebody may change something in the library. Only a courtesy: the server decides. */
export const mayChange = (item: LibraryItem, role: Role) => role !== "viewer" && (!isQuestion(item) || canEdit(item.kind, item.access));

/** What can be done with questions and dashboards in a list, and the dialogs for it, which the page has to show. */
export function useItemActions(): { act: Act; dialogs: ReactNode } {
  // They stay after the first use, because a message can stand in a dialog that closes.
  const [last, setLast] = useState<{ action: ItemAction; items: readonly LibraryItem[]; open: boolean }>();
  return {
    act: (action, items) => { setLast({ action, items, open: true }); },
    dialogs: last !== undefined && <Suspense><ItemDialogs {...last} onClose={() => { setLast({ ...last, open: false }); }} /></Suspense>,
  };
}

export function ItemMenu({ item, onAct }: { item: LibraryItem; onAct: Act }) {
  const label = `Actions for ${item.name}`;
  return (
    <Menu label={label} trigger={(props) => <IconButton {...props} icon="more" label={label} />}>
      <MenuItem onSelect={() => { onAct("move", [item]); }}>Move to a folder</MenuItem>
      <MenuItem danger onSelect={() => { onAct("delete", [item]); }}>Delete</MenuItem>
    </Menu>
  );
}
