import type { AccessLevel } from "../api/types";
import { useRowChange } from "../app/useRowChange";

/** Changes who may do what with a connection, one change at a time. `onDone` loads what is shown again. */
export function useGrantChange(onDone: () => void) {
  const { send, ...rest } = useRowChange(onDone);
  const change = (path: string, access: AccessLevel | undefined, success: string) =>
    send(
      path,
      access === undefined ? { method: "DELETE" } : { method: "PUT", body: { access } },
      success,
      "Access was not changed.",
    );
  return {
    ...rest,
    /** Without a level the default applies again. Resolves with whether it worked. */
    change: (connectionId: string, userId: string, access: AccessLevel | undefined, success: string) =>
      change(`/api/connections/${connectionId}/grants/${userId}`, access, success),
    /** The same for a group that was made in Plotgres. Without a level, it gives nothing there any more. */
    changeOfGroup: (connectionId: string, groupId: string, access: AccessLevel | undefined, success: string) =>
      change(`/api/people-groups/${groupId}/connections/${connectionId}`, access, success),
  };
}
