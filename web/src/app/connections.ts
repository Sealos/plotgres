import { createContext, use } from "react";

import type { ConnectionSummary } from "../api/types";
import type { Resource } from "../api/useResource";

export const ConnectionsContext = createContext<Resource<{ connections: readonly ConnectionSummary[] }> | undefined>(
  undefined,
);

/** The connections that the user may use. Loaded once for all screens; reload it after changing one. */
export function useConnections() {
  const connections = use(ConnectionsContext);
  if (connections === undefined) {
    throw new Error("useConnections needs a screen inside the shell");
  }
  return connections;
}
