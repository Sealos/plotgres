import { lazy, type ReactNode, Suspense, useState } from "react";

import { describeError } from "../api/failures";
import { canEdit } from "../connections/access";
import { useSession } from "../session/session";
import type { Role } from "../shell/navigation";
import { IconButton, Menu, MenuItem, useToast } from "../ui";
import { usePageNavigate } from "../app/late";
import { isQuestion, type LibraryItem } from "../app/library";
import { type Chosen, chosenFrom, referTo, useReloadLibrary } from "../app/moving";
import { useNamed } from "../app/pages";
import { recentKey } from "../app/recent";

// Few visits need one of them.
const ItemDialogs = lazy(async () => ({ default: (await import("./ItemDialogs")).ItemDialogs }));

export type ItemAction = "details" | "copy" | "move" | "transfer" | "delete" | "delete-for-good";

export type Act = (action: ItemAction, items: readonly Chosen[]) => void;

/** Whether somebody may change something in the library. Only a courtesy: the server decides. */
export const mayChange = (item: LibraryItem, role: Role) =>
  role !== "viewer" && (!isQuestion(item) || canEdit(item.kind, item.access));

/**
 * What can be done with questions and dashboards in a list, and the dialogs for it, which the page has to show.
 * The lists of the shell are loaded again after a change. `onChanged` is for what the page itself has loaded.
 */
export function useItemActions(onChanged?: () => void): { act: Act; dialogs: ReactNode } {
  // They stay after the first use, because a message can stand in a dialog that closes.
  const [last, setLast] = useState<{ action: ItemAction; items: readonly Chosen[]; open: boolean }>();
  return {
    act: (action, items) => {
      setLast({ action, items, open: true });
    },
    dialogs: last !== undefined && (
      <Suspense>
        <ItemDialogs
          {...last}
          onChanged={onChanged}
          onClose={() => {
            setLast({ ...last, open: false });
          }}
        />
      </Suspense>
    ),
  };
}

interface FilingItemsProps {
  item: Chosen;
  /** Whether this person may change it. */
  canChange: boolean;
  onAct: Act;
}

/** The part of a menu about how the library files something, also for the menu of its own page. */
export function FilingItems({ item, canChange, onAct }: FilingItemsProps) {
  const { api, user } = useSession();
  const reload = useReloadLibrary();
  const toast = useToast();
  const key = recentKey(item.kind === "question" ? "questions" : "dashboards", item.id);
  // A line of a list knows it. Each has this menu, so none may ask for itself.
  const isKnown = item.favourite !== undefined;
  const known = useNamed(isKnown ? [] : [key])(key);
  const listed = isKnown ? item : known;
  const isFavourite = listed?.favourite === true;
  const mark = async () => {
    try {
      await api.request("/api/library/favourite", {
        method: "POST",
        body: { ...referTo(item), favourite: !isFavourite },
      });
      reload();
    } catch (error) {
      toast("error", `Nothing was changed. ${describeError(error)}`);
    }
  };
  return (
    <>
      <MenuItem
        onSelect={() => {
          onAct("details", [item]);
        }}
      >
        Details
      </MenuItem>
      {listed != null && (
        <MenuItem
          onSelect={() => {
            void mark();
          }}
        >
          {isFavourite ? "Remove from favourites" : "Add to favourites"}
        </MenuItem>
      )}
      {canChange && item.kind === "dashboard" && (
        <MenuItem
          onSelect={() => {
            onAct("copy", [item]);
          }}
        >
          Make a copy
        </MenuItem>
      )}
      {canChange && (
        <MenuItem
          onSelect={() => {
            onAct("move", [item]);
          }}
        >
          Move to a folder
        </MenuItem>
      )}
      {canChange && (item.owner.id === user.id || user.role === "administrator") && (
        <MenuItem
          onSelect={() => {
            onAct("transfer", [item]);
          }}
        >
          Give to someone else
        </MenuItem>
      )}
    </>
  );
}

export function ItemMenu({ item, onAct }: { item: LibraryItem; onAct: Act }) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const reload = useReloadLibrary();
  const toast = useToast();
  const label = `Actions for ${item.name}`;
  const canChange = mayChange(item, user.role);
  if (user.look !== undefined) {
    return null; // Everything here is a change, or about the own work of the person.
  }
  const duplicate = async () => {
    try {
      const { id, name } = await (await import("./duplicate")).duplicate(api, item.id);
      toast("success", `${name} is a question of its own.`);
      reload();
      await navigate(`/questions/${id}`);
    } catch (error) {
      toast("error", `${item.name} was not duplicated. ${describeError(error)}`);
    }
  };
  return (
    <Menu label={label} trigger={(props) => <IconButton {...props} icon="more" label={label} />}>
      <FilingItems item={chosenFrom(item)} canChange={canChange} onAct={onAct} />
      {canChange && isQuestion(item) && (
        <MenuItem
          onSelect={() => {
            void duplicate();
          }}
        >
          Duplicate
        </MenuItem>
      )}
      {canChange && (
        <MenuItem
          danger
          onSelect={() => {
            onAct("delete", [chosenFrom(item)]);
          }}
        >
          Delete
        </MenuItem>
      )}
    </Menu>
  );
}
