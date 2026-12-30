import type { ExcessKind } from "../api/types";
import { useRowChange } from "../app/useRowChange";

/** Decides for which kinds of rights there is no warning about a connection. A kind that is found later has one again. */
export function useHideRights(connectionId: string, onDone: () => void) {
  const { send, ...rest } = useRowChange(onDone);
  return {
    ...rest,
    hide: (kinds: readonly ExcessKind[]) => {
      void send(
        `/api/connections/${connectionId}/rights/hidden`,
        { method: "PUT", body: { kinds } },
        kinds.length === 0 ? "Warning shown again." : "Warning hidden.",
        "The warning could not be changed.",
      );
    },
  };
}
