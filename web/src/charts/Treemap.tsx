import { type CSSProperties, use } from "react";

import { cx } from "../ui";
import { mostWords } from "./mapParts";
import { PaperContext } from "./paper";
import { inkOf, tintOf } from "./treeColors";
import { pathMark, type Room, TreeFrame } from "./TreeFrame";
import styles from "./Treemap.module.css";
import { layoutTreemap } from "./treemapLayout";
import type { TreeChart } from "./treeModel";

/** Rectangles whose areas are the values. */
export function Treemap({ chart }: { chart: TreeChart }) {
  return (
    <TreeFrame chart={chart} below={(room) => <Unnamed chart={chart} room={room} />}>
      {(room, current) => <Areas chart={chart} room={room} current={current} />}
    </TreeFrame>
  );
}

const drawn = (chart: TreeChart, { width, height, measure }: Room) => (width === 0 ? [] : layoutTreemap(chart, width, height, measure));

function Areas({ chart, room, current }: { chart: TreeChart; room: Room; current: string | undefined }) {
  // A sheet can get narrower when it is printed, and the areas with it.
  const isPaper = use(PaperContext) !== undefined;
  const across = (pixels: number) => (isPaper ? `${((100 * pixels) / room.width).toFixed(3)}%` : pixels);
  const areas = drawn(chart, room);
  // A block without room for its heading is all of its parts.
  const isCurrent = (key: string) => current === key || (current !== undefined && key.startsWith(`${current}.`) && !areas.some(({ path }) => path.join(".") === current));
  return areas.map(({ part, path, box, isHeading, lines, hasValue }) => {
    const key = path.join(".");
    return (
      <div
        key={key}
        {...pathMark(path)}
        className={cx(styles.area, isHeading && styles.heading)}
        data-current={isCurrent(key) || undefined}
        style={{
          left: across(box.left), top: box.top, width: across(box.width), height: box.height,
          background: tintOf(part.color, part.level), color: inkOf(part.color, part.level),
        } satisfies CSSProperties}
      >
        {lines.map((line, index) => <span key={index} className={styles.name}>{line}</span>)}
        {hasValue && <span className={styles.value}>{chart.format.number(part.text)}</span>}
      </div>
    );
  });
}

/** Nobody can point at an area on paper, so those without their whole name are listed below. */
function Unnamed({ chart, room }: { chart: TreeChart; room: Room }) {
  const areas = drawn(chart, room);
  const without = [
    ...chart.parts.filter((part, index) => part.children.length > 0 && !areas.some(({ isHeading, path }) => isHeading && path[0] === index)),
    ...areas.filter(({ isNamed }) => !isNamed).map(({ part }) => part),
  ];
  const more = without.length - mostWords;
  return without.length === 0 ? null : (
    <p className={styles.unnamed}>
      Too small for a name: {without.slice(0, mostWords).map((part) => `${part.part.label ?? ""} ${chart.format.number(part.text)}`).join("; ")}{more > 0 ? `; and ${String(more)} more` : ""}.
    </p>
  );
}
