import { type CSSProperties, type KeyboardEvent, useRef, useState } from "react";

import { Tooltip } from "../ui";
import { type EventGroup, type PlacedEvent } from "./events";
import styles from "./EventLines.module.css";

/** The side of a mark, in pixels: large enough for a finger. The same as in the styles. */
export const markSize = 24;

/** More names than this do not fit on the screen. */
const mostNamed = 12;

const inWords = ({ event: { name, description }, when }: PlacedEvent) =>
  `${when}: ${name}${description === "" ? "" : `, ${description}`}`;

/** Where the axes of a chart are on its canvas. */
export interface PlotArea {
  top: number;
  bottom: number;
}

/**
 * The lines of events over a chart, each with a mark at its top. Pointing at one, pressing it or reaching it with the
 * keyboard tells what happened. All marks are one stop of the Tab key, and the arrows go from one to the next.
 */
export function EventLines({ groups, area: { top, bottom } }: { groups: readonly EventGroup[]; area: PlotArea }) {
  const [current, setCurrent] = useState(0);
  const bar = useRef<HTMLDivElement>(null);
  const reached = Math.min(current, groups.length - 1);
  const onKeyDown = (event: KeyboardEvent) => {
    const next = { ArrowLeft: reached - 1, ArrowRight: reached + 1, Home: 0, End: groups.length - 1 }[event.key];
    if (next === undefined || event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    bar.current?.querySelectorAll("button")[Math.min(Math.max(next, 0), groups.length - 1)]?.focus();
  };
  return (
    <div ref={bar} role="toolbar" aria-label="Events" className={styles.events} onKeyDown={onKeyDown}>
      {groups.map(({ left, events }, index) => (
        <div
          key={index}
          className={styles.event}
          style={{ left, top: top - markSize, "--line": `${String(bottom - top + 6)}px` } as CSSProperties}
        >
          <Tooltip
            onPress
            repeatsLabel
            text={
              <span className={styles.list}>
                {events.slice(0, mostNamed).map(({ event: { name, description }, when }, place) => (
                  <span key={place} className={styles.item}>
                    <span className={styles.when}>{when}</span>
                    <strong>{name}</strong>
                    {description !== "" && <span className={styles.description}>{description}</span>}
                  </span>
                ))}
                {events.length > mostNamed && <span>and {events.length - mostNamed} more</span>}
              </span>
            }
          >
            {() => (
              <button
                type="button"
                className={styles.mark}
                tabIndex={index === reached ? 0 : -1}
                aria-label={events.map(inWords).join(". ")}
                onFocus={() => {
                  setCurrent(index);
                }}
              >
                <span className={styles.sign}>{events.length > 1 ? events.length : ""}</span>
                <span className={styles.line} aria-hidden="true" />
              </button>
            )}
          </Tooltip>
        </div>
      ))}
    </div>
  );
}
