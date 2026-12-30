import { type ReactNode, useLayoutEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import { useResource } from "../api/useResource";
import { useSession } from "../session/session";
import { Button, useToast } from "../ui";
import { holdFocus, useLatest } from "./late";
import styles from "./PagedView.module.css";
import { ResourceView } from "./ResourceView";

/** What the API sends of a long list, see docs/api.md. */
export interface Page {
  /** For the next page. null on the last one. */
  next_before: string | null;
}

interface PagedViewProps<P extends Page, Item> extends Pick<
  Parameters<typeof ResourceView>[0],
  "loading" | "failed" | "back"
> {
  /** The address of the first page. Give the element a key if it can change, so that pages of two lists are never mixed. */
  path: string;
  itemsOf: (page: P) => readonly Item[];
  more: string;
  /** `complete` is whether these are all. */
  children: (items: readonly Item[], complete: boolean) => ReactNode;
}

/** A long list, of which more is loaded on request. */
export function PagedView<P extends Page, Item>({ path, itemsOf, more, children, ...view }: PagedViewProps<P, Item>) {
  const { api } = useSession();
  const toast = useToast();
  const first = useResource<P>(path);
  /** The pages after the first one, as it was then. Once that is loaded again, they do not follow it any more. */
  const [others, setOthers] = useState<{ after: P; pages: readonly P[] }>();
  const [running, setRunning] = useState<AbortSignal>();
  const loads = useLatest();
  const end = useRef<HTMLDivElement>(null);
  const { data } = first;
  // Before the new page can be seen: later, this would also stop what a quick click on it started.
  useLayoutEffect(() => loads.stop, [loads, data]);

  async function load(after: P, before: string) {
    const moveFocus = holdFocus();
    const signal = loads.begin();
    setRunning(signal);
    try {
      const page = await api.request<P>(
        `${path}${path.includes("?") ? "&" : "?"}before=${encodeURIComponent(before)}`,
        { signal },
      );
      if (!signal.aborted) {
        setOthers((known) => ({ after, pages: [...(known?.after === after ? known.pages : []), page] }));
        if (page.next_before === null) {
          moveFocus(end.current); // The button goes away.
        }
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        toast("error", `More could not be loaded. ${describeError(error)}`);
        const failure = toApiError(error);
        if (failure.status === 403) {
          first.fail(failure);
        }
      }
    } finally {
      setRunning((current) => (current === signal ? undefined : current));
    }
  }

  return (
    <ResourceView resource={first} {...view}>
      {(page) => {
        const pages = [page, ...(others?.after === page ? others.pages : [])];
        const next = pages.at(-1)?.next_before ?? null;
        return (
          <>
            {children(pages.flatMap(itemsOf), next === null)}
            <div ref={end} tabIndex={-1} className={styles.end}>
              {next !== null && (
                <Button
                  pending={running !== undefined}
                  onClick={() => {
                    void load(page, next);
                  }}
                >
                  {more}
                </Button>
              )}
              {next === null && pages.length > 1 && "This is the end of the list."}
            </div>
          </>
        );
      }}
    </ResourceView>
  );
}
