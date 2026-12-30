import { useRef, useState } from "react";

import { describeError } from "../api/failures";
import { useSession } from "../session/session";
import { useToast } from "../ui";
import { holdFocus } from "./late";

/** Changes what stands in a list, one change at a time. `onDone` loads what is shown again. */
export function useRowChange(onDone: () => void) {
  const { api } = useSession();
  const toast = useToast();
  const [pending, setPending] = useState(false);
  const region = useRef<HTMLDivElement>(null);

  return {
    pending,
    /** For an element with tabIndex -1. It gets the focus, because the button that was pressed goes away. */
    region,
    /** Resolves with whether it worked. `failed` is the sentence before the reason if it did not. */
    send: async (
      path: string,
      request: { method: "DELETE" | "POST" | "PUT"; body?: unknown },
      success: string,
      failed: string,
    ) => {
      const moveFocus = holdFocus();
      setPending(true);
      try {
        await api.request(path, request);
        toast("success", success);
        return true;
      } catch (error) {
        toast("error", `${failed} ${describeError(error)}`);
        return false;
      } finally {
        setPending(false);
        onDone();
        moveFocus(region.current);
      }
    },
  };
}
