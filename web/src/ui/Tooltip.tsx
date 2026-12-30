import { type ReactNode, useEffect, useId, useLayoutEffect, useRef, useState } from "react";

import { cx } from "./cx";
import { Kbd } from "./Kbd";
import { isFocusMoved } from "./openDialogs";
import { placeBeside } from "./placeBeside";
import styles from "./Tooltip.module.css";

const delay = 400;

interface TooltipProps {
  text: ReactNode;
  /** The keys that do the same. */
  keys?: string | undefined;
  /** Where it opens, if there is room. */
  side?: "bottom" | "right";
  /** Also opens with a press, for text that touch could not read otherwise. */
  onPress?: boolean;
  /** The text is already the name of the control, so it is not announced again. */
  repeatsLabel?: boolean;
  /** Renders the control. Spread the props on it. */
  children: (props: { "aria-describedby"?: string }) => ReactNode;
}

/** A short explanation, shown on hover and once the keyboard gets to the control. Escape hides it. */
export function Tooltip({
  text,
  keys,
  side = "bottom",
  repeatsLabel = false,
  onPress = false,
  children,
}: TooltipProps) {
  const id = useId();
  const popover = useRef<HTMLSpanElement>(null);
  const timer = useRef<number>(undefined);

  const [open, setOpen] = useState(false);

  const hide = () => {
    window.clearTimeout(timer.current);
    popover.current?.togglePopover(false);
    setOpen(false);
  };
  const show = (wait: number) => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      popover.current?.togglePopover(true);
      setOpen(true);
    }, wait);
  };
  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
    },
    [],
  );
  useLayoutEffect(() => {
    const element = popover.current;
    const host = element?.parentElement;
    return open && element !== null && host != null
      ? placeBeside(host, element, side === "right" ? "right" : "centered")
      : undefined;
  }, [open, side]);
  // On the document, because hovering leaves the focus elsewhere. The key goes no
  // further: it would also close the dialog around the control, and lose its input.
  useEffect(() => {
    if (!open) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        popover.current?.togglePopover(false);
        setOpen(false);
      }
    };
    document.addEventListener("keydown", onKeyDown, { capture: true });
    return () => {
      document.removeEventListener("keydown", onKeyDown, { capture: true });
    };
  }, [open]);

  return (
    <span
      className={styles.host}
      style={{ anchorName: `--tooltip-${id}` }}
      onPointerEnter={(event) => {
        if (event.pointerType === "mouse") {
          show(delay);
        }
      }}
      onPointerLeave={hide}
      onPointerDown={hide}
      onClick={
        onPress
          ? () => {
              show(0);
            }
          : undefined
      }
      onFocus={(event) => {
        if (event.target.matches(":focus-visible") && !isFocusMoved()) {
          show(0);
        }
      }}
      onBlur={hide}
    >
      {children(repeatsLabel ? {} : { "aria-describedby": id })}
      <span
        ref={popover}
        id={id}
        role="tooltip"
        popover="manual"
        aria-hidden={repeatsLabel || undefined}
        className={cx(styles.tooltip, side === "right" && styles.right)}
        style={{ positionAnchor: `--tooltip-${id}` }}
      >
        {text}
        {keys !== undefined && <Kbd keys={keys} />}
      </span>
    </span>
  );
}
