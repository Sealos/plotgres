import { type ReactNode, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import { type Resource, useResource } from "../api/useResource";
import { useSession } from "../session/session";
import { Button, useToast } from "../ui";
import { useLatest } from "./late";
import { ResourceView } from "./ResourceView";

/** What the API sends of a long list, see docs/api.md. */
export interface Page {
  /** For the next page. null on the last one. */
  next_before: string | null;
}

interface PagedViewProps<P extends Page, Item> extends Pick<Parameters<typeof ResourceView>[0], "loading" | "failed" | "back"> {
  /** The address of the first page. Give the element a key if it can change, so that pages of two lists are never mixed. */
  path: string;
  itemsOf: (page: P) => readonly Item[];
  more: string;
  /** `complete` is whether these are all. */
  children: (items: readonly Item[], complete: boolean, resource: Resource<P>) => ReactNode;
}

/** A long list, of which more is loaded on request. */
export function PagedView<P extends Page, Item>({ path, itemsOf, more, children, ...view }: PagedViewProps<P, Item>) {
  const { api } = useSession();
  const toast = useToast();
  const first = useResource<P>(path);
  const [others, setOthers] = useState<readonly P[]>([]);
  const [pending, setPending] = useState(false);
  const loads = useLatest();

  async function load(before: string) {
    const signal = loads.begin();
    setPending(true);
    try {
      const page = await api.request<P>(`${path}${path.includes("?") ? "&" : "?"}before=${encodeURIComponent(before)}`, { signal });
      if (!signal.aborted) {
        setOthers((pages) => [...pages, page]);
      }
    } catch (error) {
      if (!isAborted(error, signal)) {
        toast("error", `More could not be loaded. ${describeError(error)}`);
        first.fail(toApiError(error));
      }
    } finally {
      if (!signal.aborted) {
        setPending(false);
      }
    }
  }

  return (
    <ResourceView resource={first} {...view}>
      {(page) => {
        const pages = [page, ...others];
        const next = pages.at(-1)?.next_before ?? null;
        return (
          <>
            {children(pages.flatMap(itemsOf), next === null, first)}
            {next !== null && <div><Button pending={pending} onClick={() => { void load(next); }}>{more}</Button></div>}
          </>
        );
      }}
    </ResourceView>
  );
}
