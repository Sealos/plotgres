import { useEffect, useRef } from "react";

import { useConnections } from "../app/connections";
import { useLibrary } from "../app/library";

/**
 * Says to somebody without any connection whom to ask. The shell keeps its lists, so this loads them again each time that
 * it appears: an administrator can have given access since. It says nothing about what there is that they do not see.
 */
export function NoAccess() {
  const connections = useConnections();
  const library = useLibrary();
  const reload = useRef(() => {
    connections.reload();
    library?.questions.reload();
  });
  useEffect(() => {
    reload.current();
  }, []);
  return "You do not have access to any connection yet. Ask an administrator for it.";
}
