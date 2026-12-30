import { useNavigate } from "react-router";

import { describeError } from "../api/failures";
import { useSession } from "../session/session";
import { useToast } from "../ui";
import { type NamedReference, nameOf, referTo, useReloadLibrary } from "./moving";

/** What to do with a private question whose dashboard was shared while it was in the archive. */
export type PrivateChoice = "remove" | "share";

/** Brings items back from the archive, and says so. Rejects with the answer of the server. */
export function useRestore() {
  const { api } = useSession();
  const navigate = useNavigate();
  const reload = useReloadLibrary();
  const toast = useToast();
  return async (items: readonly NamedReference[], choice?: PrivateChoice) => {
    await api.request("/api/library/restore", {
      method: "POST",
      body: { items: items.map(referTo), ...(choice === undefined ? {} : { private_questions: choice }) },
    });
    const [first] = items;
    toast("success", `${nameOf(items)} ${items.length === 1 ? "is" : "are"} back.`, {
      action:
        first !== undefined && items.length === 1
          ? {
              label: "Open",
              onSelect: () => {
                void navigate(`/${first.kind}s/${first.id}`);
              },
            }
          : undefined,
    });
    reload();
  };
}

/** The same for the message after deleting, which has no other place to say why it failed. */
export function useUndoDelete() {
  const restore = useRestore();
  const toast = useToast();
  return (items: readonly NamedReference[], onDone?: () => void) => {
    restore(items).then(onDone, (error: unknown) => {
      toast("error", `Nothing was restored. ${describeError(error)} It is still in the archive of the library.`);
    });
  };
}
