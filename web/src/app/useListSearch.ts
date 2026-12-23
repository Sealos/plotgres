import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";

/** How long somebody has to stop typing until the address has it. Browsers refuse to change it very often. */
const pause = 300;

/** What is typed into the search of a list. The address has it too, so that the list can be shared. */
export function useListSearch(): [text: string, setText: (text: string) => void] {
  const [params, setParams] = useSearchParams();
  const address = params.get("search") ?? "";
  const [{ text, known, sent }, setState] = useState<{ text: string; known: string; sent?: string }>({ text: address, known: address });
  if (known !== address) {
    // Another address was opened, unless it only got what was typed here a moment ago.
    setState({ text: address === sent || (text.startsWith(address) && address !== "") ? text : address, known: address });
  }
  useEffect(() => {
    if (text === address) {
      return undefined;
    }
    const timer = window.setTimeout(() => {
      setState((current) => ({ ...current, sent: text }));
      setParams((current) => {
        if (text === "") {
          current.delete("search");
        } else {
          current.set("search", text);
        }
        return current;
      }, { replace: true });
    }, pause);
    return () => { window.clearTimeout(timer); };
  }, [text, address, setParams]);
  return [text, (next) => { setState((current) => ({ ...current, text: next })); }];
}
