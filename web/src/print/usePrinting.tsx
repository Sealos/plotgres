import { Fragment, type ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal, flushSync } from "react-dom";

import { Button, isMac } from "../ui";
import { whenDrawn } from "./drawn";
import { createHiddenAddress } from "./hiddenAddress";
import { Sheet } from "./Sheet";
import styles from "./usePrinting.module.css";

interface Printable {
  /** How many answers are still on their way. Asked again and again, because not all of them draw the page anew. */
  pending: () => number;
  /** Makes the sheet from what is on the screen now. Undefined while there is nothing to print: then the browser prints the page. */
  sheet: (() => ReactNode) | undefined;
  /** Whether what follows # in the address is a secret, see createHiddenAddress. */
  hidesAddress?: boolean;
}

/** How often it looks whether every answer is there, in milliseconds. */
const looks = 80;
/** How long a sheet stays after the browser was asked to print it, in milliseconds. */
const stays = 60_000;

/** Whether another page shows this one in a frame. */
const isFramed = () => window.parent !== window;

/**
 * Prints a sheet of its own in place of the page, so that nothing on the screen changes. `print` waits for the answers that are
 * on their way, and Ctrl+P does the same. The menu of the browser does not let a page wait: it gets what is there.
 */
export function usePrinting({ pending, sheet, hidesAddress = false }: Printable): {
  print: (() => void) | undefined;
  element: ReactNode;
} {
  const [phase, setPhase] = useState<"waiting" | "drawing" | "printing">();
  const [content, setContent] = useState<ReactNode>();
  const paper = useRef<HTMLDivElement>(null);
  /** Whether the sheet that is there is the one to print. It is not any more once the browser has printed it. */
  const isPrepared = useRef(false);
  /** Each sheet is drawn from nothing, also in the place of another one. */
  const count = useRef(0);
  const latest = useRef({ pending, sheet });
  useLayoutEffect(() => {
    latest.current = { pending, sheet };
  });

  const [address] = useState(createHiddenAddress);
  const remove = useCallback(() => {
    address.restore();
    isPrepared.current = false;
    setPhase(undefined);
    setContent(undefined);
  }, [address]);
  useEffect(() => address.restore, [address]);
  const begin = useCallback(() => {
    const { sheet: make } = latest.current;
    setPhase(make === undefined ? undefined : "drawing");
    count.current += 1;
    setContent(make && <Fragment key={count.current}>{make()}</Fragment>);
  }, []);

  useEffect(() => {
    if (phase !== "waiting") {
      return;
    }
    let wasReady = false;
    const timer = window.setInterval(() => {
      const isReady = latest.current.pending() === 0;
      // Twice, because a chart that just appeared can ask for its events.
      if (isReady && wasReady) {
        begin();
      }
      wasReady = isReady;
    }, looks);
    return () => {
      window.clearInterval(timer);
    };
  }, [phase, begin]);

  useEffect(() => {
    const element = paper.current;
    if (phase !== "drawing" || element === null) {
      return;
    }
    let isGone = false;
    const prepare = async () => {
      await whenDrawn(element);
      if (!isGone && hidesAddress) {
        address.hide();
        // Another process of the browser writes the address on the paper, and learns of this a moment later.
        await new Promise((resolve) => {
          setTimeout(resolve, 60);
        });
      }
      if (!isGone) {
        isPrepared.current = true;
        setPhase("printing");
        window.print();
      }
    };
    void prepare();
    return () => {
      isGone = true;
    };
  }, [phase, hidesAddress, address]);

  // Some browsers return from print() at once and read the page later, also again for another size of paper. While their dialog is
  // open, the page hears nothing. So the sheet stays until somebody uses the page.
  useEffect(() => {
    if (phase !== "printing") {
      return;
    }
    const timer = window.setTimeout(remove, stays);
    window.addEventListener("pointerdown", remove, { capture: true });
    window.addEventListener("keydown", remove, { capture: true });
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pointerdown", remove, { capture: true });
      window.removeEventListener("keydown", remove, { capture: true });
    };
  }, [phase, remove]);

  useEffect(() => {
    const before = () => {
      if (hidesAddress) {
        address.hide();
      }
      const { sheet: make } = latest.current;
      // In a frame, this can be the page around it that prints, with no more room than the frame has.
      if (make === undefined || isFramed() || isPrepared.current) {
        return;
      }
      flushSync(() => {
        setPhase("printing");
        count.current += 1;
        setContent(<Fragment key={count.current}>{make()}</Fragment>);
      });
      isPrepared.current = true;
    };
    const after = () => {
      address.restore();
      isPrepared.current = false;
    };
    window.addEventListener("beforeprint", before);
    window.addEventListener("afterprint", after);
    return () => {
      window.removeEventListener("beforeprint", before);
      window.removeEventListener("afterprint", after);
    };
  }, [hidesAddress, address]);

  const canPrint = sheet !== undefined;
  const print = useCallback(() => {
    setPhase("waiting");
  }, []);
  useEffect(() => {
    if (!canPrint) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      const isOther = event.shiftKey || event.altKey || (isMac ? event.ctrlKey : event.metaKey);
      if (
        event.key.toLowerCase() === "p" &&
        (isMac ? event.metaKey : event.ctrlKey) &&
        !isOther &&
        !event.defaultPrevented
      ) {
        event.preventDefault();
        if (!event.repeat) {
          print();
        }
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [canPrint, print]);

  // The style sheet of this module hides the rest of the page then, but only on paper.
  const isThere = content !== undefined;
  useLayoutEffect(() => {
    if (!isThere) {
      return;
    }
    const root = document.documentElement;
    root.classList.add(styles.printing ?? "");
    return () => {
      root.classList.remove(styles.printing ?? "");
    };
  }, [isThere]);

  const awaited = phase === "waiting" ? pending() : 0;
  const element = (
    <>
      {awaited > 0 && (
        <div role="status" className={styles.waiting}>
          <span>
            {awaited === 1
              ? "Waiting for 1 result before printing."
              : `Waiting for ${String(awaited)} results before printing.`}
          </span>
          <Button onClick={begin}>{awaited === 1 ? "Print without it" : "Print without them"}</Button>
          <Button variant="quiet" onClick={remove}>
            Cancel
          </Button>
        </div>
      )}
      {isThere && createPortal(<Sheet ref={paper}>{content}</Sheet>, document.body)}
    </>
  );
  return { print: canPrint ? print : undefined, element };
}
