import { use, useCallback, useMemo, useSyncExternalStore } from "react";
import { type DataRouter, type Location, UNSAFE_DataRouterContext, UNSAFE_DataRouterStateContext } from "react-router";

/*
 * The address of a list with what is in its search field: the only place that knows both. The router draws a new address in
 * a transition, so useSearchParams() can still have the one before while somebody types or presses a filter. Whatever is made
 * from that brings back an old search, or drops a filter.
 */

/** How long somebody has to stop typing until the address has it. Browsers refuse to change it very often. */
const pause = 300;

class ListAddress {
  /** What was typed into the search field, until an address is opened that has another search. */
  private typed: string | undefined;
  /** What the field had when such an address was opened, until the page shows that one. */
  private leaving: string | undefined;
  private timer: number | undefined;
  private readonly listeners = new Set<() => void>();
  private readonly router: DataRouter;

  constructor(router: DataRouter) {
    this.router = router;
    let last = router.state.location;
    // As long as the router lives, and before anything that is drawn hears of the change.
    router.subscribe(({ location }) => {
      if (location !== last && (location.pathname !== last.pathname || this.typed !== searchIn(location.search))) {
        this.leaving = this.typed ?? this.leaving;
        this.typed = undefined;
      }
      last = location;
    });
  }

  readonly subscribe = (listener: () => void) => {
    const leave = this.router.subscribe(listener);
    this.listeners.add(listener);
    return () => {
      leave();
      this.listeners.delete(listener);
    };
  };

  /** What the field has in place of the search of the address `drawn`, if that is behind. */
  text(drawn: Location): string | undefined {
    return this.typed ?? (drawn === this.router.state.location ? undefined : this.leaving);
  }

  /** The page shows the address `drawn` now. */
  arrive(drawn: Location) {
    if (drawn === this.router.state.location) {
      this.leaving = undefined;
    }
  }

  /** The part of the address after the path, for a page that is drawn at `drawn`. */
  search(drawn: Location): string {
    const now = this.router.state.location;
    if (now.pathname !== drawn.pathname) {
      // Another page is on its way. Until it is there, this one stays as it is.
      return drawn.search;
    }
    return this.withTyped(now.search);
  }

  type(text: string, drawn: Location) {
    if (this.router.state.location.pathname !== drawn.pathname) {
      return; // It would get into the search of the page that is on its way.
    }
    this.typed = text;
    this.wait();
    this.listeners.forEach((listener) => {
      listener();
    });
  }

  readonly stopWaiting = () => {
    window.clearTimeout(this.timer);
  };

  private wait() {
    this.stopWaiting();
    this.timer = window.setTimeout(() => {
      this.send();
    }, pause);
  }

  private send() {
    const { location, navigation } = this.router.state;
    if (navigation.state !== "idle") {
      this.wait(); // Changing the address now would stop the page that is being opened.
      return;
    }
    const search = this.withTyped(location.search);
    if (search !== location.search) {
      void this.router.navigate({ search }, { replace: true });
    }
  }

  private withTyped(search: string): string {
    if (this.typed === undefined || this.typed === searchIn(search)) {
      return search;
    }
    const next = new URLSearchParams(search);
    if (this.typed === "") {
      next.delete("search");
    } else {
      next.set("search", this.typed);
    }
    return next.size === 0 ? "" : `?${next.toString()}`;
  }
}

const searchIn = (address: string) => new URLSearchParams(address).get("search") ?? "";

const addresses = new WeakMap<DataRouter, ListAddress>();

function addressOf(router: DataRouter): ListAddress {
  const known = addresses.get(router) ?? new ListAddress(router);
  addresses.set(router, known);
  return known;
}

/** The address, and where the page is that is drawn now. React Router has no other way to learn both. */
export function useAddressStore(): { store: ListAddress; drawn: Location } {
  const router = use(UNSAFE_DataRouterContext)?.router;
  const drawn = use(UNSAFE_DataRouterStateContext)?.location;
  if (router === undefined || drawn === undefined) {
    throw new Error("A list needs a router that was made with createBrowserRouter or createMemoryRouter");
  }
  return { store: addressOf(router), drawn };
}

/**
 * The parameters in the address as they are now, with what is in the search field. Every link that changes some of them and
 * keeps the others starts from these. React draws a change of them at once, not in the transition of the router, so the link
 * is right when it is pressed, copied or opened in a new tab.
 */
export function useListAddress(): URLSearchParams {
  const { store, drawn } = useAddressStore();
  const search = useSyncExternalStore(
    store.subscribe,
    useCallback(() => store.search(drawn), [store, drawn]),
  );
  return useMemo(() => new URLSearchParams(search), [search]);
}
