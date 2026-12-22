import { type ReactNode, useEffect, useId, useRef } from "react";

import styles from "./Tooltip.module.css";

const delay = 400;

interface TooltipProps {
  text: string;
  /** The text is already the name of the control, so it is not announced again. */
  repeatsLabel?: boolean;
  /** Renders the control. Spread the props on it. */
  children: (props: { "aria-describedby"?: string }) => ReactNode;
}

/** A short explanation, shown on hover and on keyboard focus. Escape hides it. */
export function Tooltip({ text, repeatsLabel = false, children }: TooltipProps) {
  const id = useId();
  const popover = useRef<HTMLSpanElement>(null);
  const timer = useRef<number>(undefined);

  const hide = () => {
    window.clearTimeout(timer.current);
    popover.current?.togglePopover(false);
  };
  const show = (wait: number) => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      popover.current?.togglePopover(true);
    }, wait);
  };
  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
    },
    [],
  );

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
      onFocus={(event) => {
        if (event.target.matches(":focus-visible")) {
          show(0);
        }
      }}
      onBlur={hide}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          hide();
        }
      }}
    >
      {children(repeatsLabel ? {} : { "aria-describedby": id })}
      <span
        ref={popover}
        id={id}
        role="tooltip"
        popover="manual"
        aria-hidden={repeatsLabel || undefined}
        className={styles.tooltip}
        style={{ positionAnchor: `--tooltip-${id}` }}
      >
        {text}
      </span>
    </span>
  );
}
