import { type CSSProperties, use } from "react";

import { cx } from "../ui";
import { PaperContext } from "./paper";
import { inkOf, tintOf } from "./treeColors";
import { pathMark, type Room, TreeFrame } from "./TreeFrame";
import styles from "./Treemap.module.css";
import { layoutTreemap } from "./treemapLayout";
import type { TreeChart, TreePart } from "./treeModel";
import { Unnamed } from "./Unnamed";

/** Rectangles whose areas are the values. */
export function Treemap({ chart }: { chart: TreeChart }) {
  return (
    <TreeFrame chart={chart} below={(room) => <Unnamed chart={chart} parts={withoutName(chart, room)} />}>
      {(room, current) => <Areas chart={chart} room={room} current={current} />}
    </TreeFrame>
  );
}

const drawn = (chart: TreeChart, { width, height, measure }: Room) =>
  width === 0 ? [] : layoutTreemap(chart, width, height, measure);

/** The blocks and areas that have no room for their whole name. */
function withoutName(chart: TreeChart, room: Room): readonly TreePart[] {
  const areas = drawn(chart, room);
  return [
    ...chart.parts.filter(
      (part, index) => part.children.length > 0 && !areas.some(({ isHeading, path }) => isHeading && path[0] === index),
    ),
    ...areas.filter(({ isNamed }) => !isNamed).map(({ part }) => part),
  ];
}

function Areas({ chart, room, current }: { chart: TreeChart; room: Room; current: string | undefined }) {
  // A sheet can get narrower when it is printed, and the areas with it.
  const isPaper = use(PaperContext) !== undefined;
  const across = (pixels: number) => (isPaper ? `${((100 * pixels) / room.width).toFixed(3)}%` : pixels);
  const areas = drawn(chart, room);
  // A block without room for its heading is all of its parts.
  const isCurrent = (key: string) =>
    current === key ||
    (current !== undefined && key.startsWith(`${current}.`) && !areas.some(({ path }) => path.join(".") === current));
  return areas.map(({ part, path, box, isHeading, lines, hasValue }) => {
    const key = path.join(".");
    return (
      <div
        key={key}
        {...pathMark(path)}
        className={cx(styles.area, isHeading && styles.heading)}
        data-current={isCurrent(key) || undefined}
        style={
          {
            left: across(box.left),
            top: box.top,
            width: across(box.width),
            height: box.height,
            background: tintOf(part.color, part.level),
            color: inkOf(part.color, part.level),
          } satisfies CSSProperties
        }
      >
        {lines.map((line, index) => (
          <span key={index} className={styles.name}>
            {line}
          </span>
        ))}
        {hasValue && <span className={styles.value}>{chart.format.number(part.text)}</span>}
      </div>
    );
  });
}
