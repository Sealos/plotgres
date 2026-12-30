import { useEffect, useRef } from "react";

import { useToast } from "../ui";
import { writeDraft } from "./drafts";
import { useSession } from "./session";

/**
 * Keeps unsaved work under a name, and forgets it once `value` is undefined. Pass the same
 * object until it changes. Says so if the browser cannot store it.
 */
export function useKeepDraft(name: string, value: object | undefined) {
  const { user } = useSession();
  const toast = useToast();
  const told = useRef(false);
  useEffect(() => {
    const stored = writeDraft(user.id, name, value);
    if (!stored && !told.current) {
      toast(
        "error",
        "Your browser cannot store your unsaved changes. Save them before you reload or close this tab, or they are lost.",
      );
    }
    told.current = !stored;
  }, [user.id, name, value, toast]);
}
