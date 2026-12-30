import { use, useRef } from "react";

import { FigureNote } from "./FigureNote";
import { nullLabel } from "./format";
import styles from "./Gauge.module.css";
import type { GaugeChart, GaugeRange } from "./gaugeModel";
import { LongNumber } from "./LongNumber";
import { fitNote, sizeWithNote, useRoom } from "./noteRoom";
import { PartContext, pointBelow } from "./part";

const colors: Record<GaugeRange["color"], string> = {
  red: "var(--color-danger)",
  orange: "var(--color-warning)",
  green: "var(--color-success)",
  blue: "var(--chart-1)",
  gray: "var(--color-text-muted)",
};
const colorOf = (color: GaugeRange["color"]) => colors[color];

/** The middle of the half circle, in the units of the drawing. */
const middle = { x: 100, y: 100 };
const at = (share: number, radius: number) => {
  const angle = Math.PI * (1 - share);
  return `${(middle.x + radius * Math.cos(angle)).toFixed(2)} ${(middle.y - radius * Math.sin(angle)).toFixed(2)}`;
};
/** A part of a ring, from one share of the half circle to another. */
const ring = (from: number, to: number, inner: number, outer: number) =>
  `M${at(from, outer)}A${String(outer)} ${String(outer)} 0 0 1 ${at(to, outer)}L${at(to, inner)}A${String(inner)} ${String(inner)} 0 0 0 ${at(from, inner)}Z`;

/** How high the smallest dial is with its ends, in pixels: see .dial in the styles. */
const smallestDial = 76;

/** Everything that the drawing says is written below it too. So nobody needs its colours, or to see it. */
export function Gauge({ chart }: { chart: GaugeChart }) {
  const { value, number, row, label, low, high, ranges, current, goal, color, format, part } = chart;
  const handler = use(PartContext);
  const text = value === null ? nullLabel : format.number(value);
  const write = (end: number) => format.number(String(end));
  const shareOf = (place: number) => Math.min(Math.max((place - low) / (high - low), 0), 1);
  const now = current === undefined ? undefined : ranges[current];
  const nameOf = ({ start, end, label: name }: GaugeRange) =>
    `${name === "" ? "" : `${name}: `}${write(start)} to ${write(end)}`;
  const element = useRef<HTMLDivElement>(null);
  const room = useRoom(element);
  const notes = row === undefined ? [] : [row.text, ...row.short];
  const whole = fitNote(notes, room, smallestDial);
  // Without room for the smallest dial and the note, the number stands alone with it: what is around it is only a picture.
  const isLow = row !== undefined && room !== undefined && room.height < smallestDial + whole.height;
  const { form, size } = isLow ? sizeWithNote(notes, text, room, 0.68) : { form: whole.form, size: undefined };
  return (
    <div ref={element} className={styles.gauge} data-low={isLow || undefined}>
      <div className={styles.dial}>
        <svg aria-hidden="true" viewBox="0 0 200 104">
          <path d={ring(0, 1, 62, 84)} style={{ fill: "var(--color-track)" }} />
          {number !== undefined && shareOf(number) > 0 && (
            <path
              d={ring(0, shareOf(number), 62, 84)}
              style={{ fill: now === undefined ? `var(--chart-${String(color)})` : colorOf(now.color) }}
            />
          )}
          {/* A gap between two ranges shows where one ends, also without their colours. */}
          {ranges.map(({ start, end, color: own }, index) => (
            <path
              key={index}
              d={ring(
                shareOf(start) + (index > 0 ? 0.004 : 0),
                Math.max(shareOf(end) - (index < ranges.length - 1 ? 0.004 : 0), shareOf(start) + 0.005),
                87,
                index === current ? 98 : 93,
              )}
              style={{ fill: colorOf(own) }}
            />
          ))}
          {goal !== undefined && goal.number >= low && goal.number <= high && (
            <path
              d={`M${at(shareOf(goal.number), 56)}L${at(shareOf(goal.number), 99)}`}
              style={{ fill: "none", stroke: "var(--color-text)", strokeWidth: 3 }}
            />
          )}
        </svg>
        <p className={value === null ? styles.none : styles.value} style={{ fontSize: size }}>
          {handler === undefined ? (
            <LongNumber>{text}</LongNumber>
          ) : (
            <button
              type="button"
              className={styles.part}
              aria-label={`${text}. ${handler.action}`}
              onClick={(event) => {
                handler.choose(part, pointBelow(event.currentTarget));
              }}
            >
              <LongNumber>{text}</LongNumber>
            </button>
          )}
        </p>
        <p className={isLow ? "visually-hidden" : styles.ends}>
          <span>{write(low)}</span>
          <span>
            <span className="visually-hidden">to </span>
            {write(high)}
          </span>
        </p>
      </div>
      {row !== undefined && <FigureNote texts={notes} form={form} isWarning={row.isOldest} />}
      <div className={isLow ? "visually-hidden" : styles.rest}>
        <p className={styles.label}>{label}</p>
        {now !== undefined && <p className={styles.now}>{nameOf(now)}</p>}
        {goal !== undefined && (
          <p className={styles.label}>
            {goal.label}: {format.number(goal.text)}
          </p>
        )}
        {ranges.length > 1 && (
          <ul className={styles.ranges} aria-label="Ranges">
            {ranges.map((range, index) => (
              <li key={index} data-current={index === current || undefined}>
                <span className={styles.key} style={{ background: colorOf(range.color) }} />
                {nameOf(range)}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
