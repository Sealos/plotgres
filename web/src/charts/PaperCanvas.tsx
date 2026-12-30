import { init } from "echarts/core";
import { use, useLayoutEffect, useMemo, useRef, useState } from "react";

import { linesOf } from "./eventArea";
import { type EventGroup, placeEvents } from "./events";
import type { PlotArea } from "./EventLines";
import type { ChartCanvasProps } from "./ChartCanvas";
import { describeChart } from "./model";
import { pieOption, seriesOption } from "./options";
import { PaperContext, waitingMark } from "./paper";
import styles from "./Paper.module.css";
import { readColors } from "./readColors";

/** More events than this are not listed one by one. */
const mostListed = 30;

/** How many pixels of a picture are one of the page. */
export const pictureRatio = 2;

/**
 * A chart for a sheet of paper or a picture. It is drawn once and at once, because the browser does not wait before it prints.
 * On paper it is an SVG, so that it stays sharp, its texts can be found, and it gets larger or smaller with its sheet.
 */
export function PaperCanvas({ chart, hidden, averaged, events }: ChartCanvasProps) {
  const paper = use(PaperContext);
  const container = useRef<HTMLDivElement>(null);
  const placed = useMemo(() => placeEvents(chart, events), [chart, events]);
  const [drawn, setDrawn] = useState<{ width: number; groups: readonly EventGroup[]; area: PlotArea }>();
  const height = paper?.height ?? 300;
  const isPaper = paper?.kind !== "picture";

  useLayoutEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    const width = element.clientWidth;
    const created = init(element, null, {
      renderer: isPaper ? "svg" : "canvas",
      devicePixelRatio: pictureRatio,
      width,
      height,
    });
    const colors = readColors(element);
    created.setOption(
      chart.type === "pie"
        ? pieOption(chart, hidden, colors, false)
        : seriesOption(chart, hidden, colors, width, false, height, averaged, placed.length > 0),
    );
    // The size of what it draws follows its place from now on.
    const svg = element.querySelector("svg");
    svg?.setAttribute("viewBox", `0 0 ${String(width)} ${String(height)}`);
    setDrawn({
      width,
      ...(placed.length === 0 ? { groups: [], area: { top: 0, bottom: 0 } } : linesOf(created, placed, width, height)),
    });
    return () => {
      created.dispose();
    };
  }, [chart, hidden, averaged, placed, height, isPaper]);

  const percent = (part: number, whole: number) => `${((100 * part) / Math.max(whole, 1)).toFixed(3)}%`;
  const all = (drawn?.groups ?? []).flatMap((group, index) =>
    group.events.map((event) => ({ ...event, number: index + 1 })),
  );
  return (
    <div {...(drawn === undefined ? waitingMark : {})}>
      <div className={styles.drawing}>
        <div
          ref={container}
          role="img"
          aria-label={describeChart(chart, hidden)}
          className={styles.canvas}
          data-scales={(isPaper && drawn !== undefined) || undefined}
          style={{ height }}
        />
        {drawn?.groups.map(({ left }, index) => (
          <div
            key={index}
            className={styles.event}
            style={{
              left: percent(left, drawn.width),
              top: percent(drawn.area.top, height),
              height: percent(drawn.area.bottom - drawn.area.top, height),
            }}
          >
            <span className={styles.line} />
            <span className={styles.sign}>{index + 1}</span>
          </div>
        ))}
      </div>
      {all.length > 0 && (
        // Nobody can point at the marks here.
        <ul aria-label="Events" className={styles.list}>
          {all.slice(0, mostListed).map(({ number, when, event }, index) => (
            <li key={index}>
              <span className={styles.number}>{number}</span> {when}: <strong>{event.name}</strong>
              {event.description !== "" && `, ${event.description}`}
            </li>
          ))}
          {all.length > mostListed && <li>{`and ${(all.length - mostListed).toLocaleString("en")} more events`}</li>}
        </ul>
      )}
    </div>
  );
}
