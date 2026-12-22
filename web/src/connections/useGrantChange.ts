import { useRef, useState } from "react";

import { describeError } from "../api/failures";
import type { AccessLevel } from "../api/types";
import { holdFocus } from "../app/late";
import { useSession } from "../session/session";
import { useToast } from "../ui";

/** Changes who may do what with a connection, one change at a time. `onDone` loads what is shown again. */
export function useGrantChange(onDone: () => void) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const region = useRef<HTMLDivElement>(null);

  return {
    pending,
    /** For an element with tabIndex -1. It gets the focus, because the button that was pressed goes away. */
    region,
    /** Without a level the default applies again. Resolves with whether it worked. */
    change: async (connectionId: string, userId: string, access: AccessLevel | undefined, success: string) => {
      const moveFocus = holdFocus();
      setPending(true);
      try {
        await api.request(
          `/api/connections/${connectionId}/grants/${userId}`,
          access === undefined ? { method: "DELETE" } : { method: "PUT", body: { access } },
        );
        toast("success", success);
        return true;
      } catch (error) {
        toast("error", `The access was not changed. ${describeError(error)}`);
        return false;
      } finally {
        setPending(false);
        onDone();
        moveFocus(region.current);
      }
    },
  };
}
