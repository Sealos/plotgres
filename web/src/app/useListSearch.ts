import { useCallback, useEffect, useSyncExternalStore } from "react";
import { useSearchParams } from "react-router";

import { useAddressStore } from "./listAddress";

/** What is typed into the search of a list. The address has it too, so that the list can be shared. */
export function useListSearch(): [text: string, setText: (text: string) => void] {
  const [params] = useSearchParams();
  const { store, drawn } = useAddressStore();
  const typed = useSyncExternalStore(
    store.subscribe,
    useCallback(() => store.text(drawn), [store, drawn]),
  );
  useEffect(() => {
    store.arrive(drawn);
  }, [store, drawn]);
  useEffect(() => store.stopWaiting, [store]);
  // Another address that is opened changes the field together with the page, and not before it.
  return [
    typed ?? params.get("search") ?? "",
    (text) => {
      store.type(text, drawn);
    },
  ];
}
