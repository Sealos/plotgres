import { useEffect, useMemo, useState } from "react";

import { useResource } from "../api/useResource";
import type { ItemReference } from "./moving";

/** How long somebody has to stop typing until the server is asked. */
const pause = 300;
/** The server refuses more. */
const longest = 200;

/**
 * What the server finds for a search: also by the names of people, and by the SQL for those who may see
 * it, which the lists do not have. What the browser finds by itself is there at once, and this joins it.
 */
export function useFound(text: string): ReadonlySet<string> {
  const [asked, setAsked] = useState(text);
  useEffect(() => {
    const timer = window.setTimeout(() => { setAsked(text); }, pause);
    return () => { window.clearTimeout(timer); };
  }, [text]);
  const query = asked.trim().slice(0, longest);
  // An old answer says nothing about what was typed since.
  const { data } = useResource<{ items: readonly ItemReference[] }>(query === "" || asked !== text ? undefined : `/api/library/search?q=${encodeURIComponent(query)}`);
  return useMemo(() => new Set(data?.items.map(({ id }) => id)), [data]);
}
