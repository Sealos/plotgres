import { type KeyboardEvent, type PointerEvent, useRef } from "react";

import { cx } from "./cx";
import styles from "./Splitter.module.css";

interface SplitterProps {
  /** Names what gets larger or smaller, for example "Height of the editor". */
  label: string;
  /** The direction of the line. A vertical one is between things side by side. */
  orientation: "vertical" | "horizontal";
  /** The size of the part before the line, in pixels or in percent. */
  value: number;
  min: number;
  max: number;
  /** By an arrow key. */
  step: number;
  onChange: (value: number) => void;
  /** Restores the original size on a double click. */
  onReset: () => void;
  /** How many units one pixel is, for a value in percent. */
  unitsPerPixel?: (separator: HTMLElement) => number;
}

/** A line between two parts of a screen that resizes them, by dragging or with the arrow keys. */
export function Splitter({
  label,
  orientation,
  value,
  min,
  max,
  step,
  onChange,
  onReset,
  unitsPerPixel = () => 1,
}: SplitterProps) {
  const drag = useRef<{ start: number; value: number; units: number }>(undefined);
  const set = (next: number) => {
    onChange(Math.min(Math.max(next, min), max));
  };
  const along = (event: PointerEvent) => (orientation === "vertical" ? event.clientX : event.clientY);

  function onKeyDown(event: KeyboardEvent) {
    const next = {
      [orientation === "vertical" ? "ArrowLeft" : "ArrowUp"]: value - step,
      [orientation === "vertical" ? "ArrowRight" : "ArrowDown"]: value + step,
      Home: min,
      End: max,
    }[event.key];
    if (next !== undefined) {
      event.preventDefault();
      set(next);
    }
  }

  return (
    <div
      role="separator"
      aria-label={label}
      aria-orientation={orientation}
      aria-valuenow={Math.round(value)}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      className={cx(styles.splitter, styles[orientation])}
      onKeyDown={onKeyDown}
      onDoubleClick={onReset}
      onPointerDown={(event) => {
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = { start: along(event), value, units: unitsPerPixel(event.currentTarget) };
      }}
      onPointerMove={(event) => {
        if (drag.current !== undefined) {
          set(drag.current.value + (along(event) - drag.current.start) * drag.current.units);
        }
      }}
      onLostPointerCapture={() => {
        drag.current = undefined;
      }}
    />
  );
}
