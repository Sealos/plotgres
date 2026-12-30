import { type RefObject, useEffect, useMemo, useRef, useState } from "react";

import { type Door, publicDoor, SignedDoor, type TokenMessage, type TokenNeededMessage } from "./door";

const isTokenMessage = (data: unknown): data is TokenMessage =>
  typeof data === "object" &&
  data !== null &&
  "type" in data &&
  data.type === "plotgres:token" &&
  "token" in data &&
  typeof data.token === "string";

// It has nothing in it, so it does not matter who gets it. Only the listed sites can show this page anyway.
const askAround = () => {
  window.parent.postMessage({ type: "plotgres:token-needed" } satisfies TokenNeededMessage, "*");
};

interface OpenDoor {
  door: Door;
  /** Another one means that nothing of before may stay on the screen. */
  key: string;
  /** The token that belongs into the address now. */
  current: () => string;
}

/**
 * How to ask the server with the token of the address. With `signed`, the page around this one can bring a new token at any time.
 * `sites` are those that may do so, once they are known. `onOther` hears of a token that shows something else.
 */
export function useDoor(
  token: string,
  signed: boolean,
  sites: RefObject<readonly string[] | undefined>,
  onOther: (token: string) => void,
): OpenDoor {
  const [first, setFirst] = useState(token);
  const open = useMemo<OpenDoor & { signedDoor?: SignedDoor }>(() => {
    if (!signed) {
      return { door: publicDoor(token), key: token, current: () => token };
    }
    const door = new SignedDoor(first, askAround, (next) => {
      setFirst(next);
      onOther(next);
    });
    return { door, key: first, current: door.current, signedDoor: door };
  }, [signed, signed ? first : token, onOther]); // oxlint-disable-line react/exhaustive-deps -- A signed one keeps its door while its token is renewed.
  const { signedDoor } = open;
  const before = useRef(token);
  useEffect(() => {
    if (before.current !== token) {
      // The page around this one changed the address.
      before.current = token;
      signedDoor?.accept(token);
    }
  }, [token, signedDoor]);
  useEffect(() => {
    if (signedDoor === undefined) {
      return undefined;
    }
    const listen = ({ source, origin, data }: MessageEvent<unknown>) => {
      if (
        source === window.parent &&
        source !== window &&
        (sites.current?.includes(origin) ?? true) &&
        isTokenMessage(data)
      ) {
        signedDoor.accept(data.token);
      }
    };
    window.addEventListener("message", listen);
    signedDoor.start();
    return () => {
      window.removeEventListener("message", listen);
      signedDoor.stop();
    };
  }, [signedDoor, sites]);
  return open;
}
