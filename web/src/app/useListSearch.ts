import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router";

/** How long somebody has to stop typing until the address has it. Browsers refuse to change it very often. */
const pause = 300;

/** What is typed into the search of a list. The address has it too, so that the list can be shared. */
export function useListSearch(): [text: string, setText: (text: string) => void] {
  const [params, setParams] = useSearchParams();
  const address = params.get("search") ?? "";
  const [text, setText] = useState(address);
  /** What was typed here and is on its way into the address, the oldest first. */
  const sent = useRef<string[]>([]);
  // Not while it renders: the router shows a new address in a transition, and a key can be pressed before that ends.
  useLayoutEffect(() => {
    const place = sent.current.indexOf(address);
    if (place >= 0) {
      // What was typed since stays.
      sent.current = sent.current.slice(place + 1);
    } else {
      // Another address was opened.
      sent.current = [];
      setText(address);
    }
  }, [address]);
  useEffect(() => {
    if (text === address) {
      return undefined;
    }
    const timer = window.setTimeout(() => {
      sent.current.push(text);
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
  return [text, setText];
}
