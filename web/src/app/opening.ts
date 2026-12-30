import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";

/** What a link opens on the page that it leads to. */
export type Opened = "share" | "add-user";

/** The state of such a link. */
export const opening = (what: Opened) => ({ opens: what });

/** Whether a link asked this page to open something. Only once: not after Back, or when the page is loaded again. */
export function useOpened(what: Opened): boolean {
  const location = useLocation();
  const navigate = useNavigate();
  const isAsked = (location.state as Partial<ReturnType<typeof opening>> | null)?.opens === what;
  const [wasAsked] = useState(isAsked);
  useEffect(() => {
    if (isAsked) {
      void navigate(
        { pathname: location.pathname, search: location.search, hash: location.hash },
        { replace: true, state: null },
      );
    }
  }, [isAsked, location, navigate]);
  return wasAsked;
}
