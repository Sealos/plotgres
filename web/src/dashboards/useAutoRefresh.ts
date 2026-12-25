import { useSession } from "../session/session";
import { type AutoRefresh, useRepeat } from "../app/useRepeat";

/** useRepeat for a page that needs a session: it stops when that ends. */
export function useAutoRefresh({ seconds, ...options }: AutoRefresh) {
  const { ended } = useSession();
  useRepeat({ ...options, seconds: ended ? null : seconds });
}
