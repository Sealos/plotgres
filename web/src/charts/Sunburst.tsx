import { use } from "react";

import { cx } from "../ui";
import { PaperContext } from "./paper";
import styles from "./Sunburst.module.css";
import { type Arc, layoutSunburst, legendRow, outlineOf } from "./sunburstLayout";
import { inkOf, tintOf } from "./treeColors";
import { pathMark, type Room, TreeFrame } from "./TreeFrame";
import type { TreeChart } from "./treeModel";
import { Unnamed } from "./Unnamed";

/** Rings around each other, whose arcs are the values. */
export function Sunburst({ chart }: { chart: TreeChart }) {
  return (
    <TreeFrame
      chart={chart}
      below={({ width, height, measure }) => (
        <Unnamed
          chart={chart}
          parts={layoutSunburst(chart, width, height, measure, true)
            .arcs.filter(({ name, part }) => name === undefined && part.level > 0)
            .map(({ part }) => part)}
        />
      )}
    >
      {(room, current) => <Rings chart={chart} room={room} current={current} />}
    </TreeFrame>
  );
}

function Rings({ chart, room, current }: { chart: TreeChart; room: Room; current: string | undefined }) {
  const isPaper = use(PaperContext) !== undefined;
  const { diameter, arcs, total, legend } = layoutSunburst(chart, room.width, room.height, room.measure, isPaper);
  const reached = arcs.find(({ path }) => path.join(".") === current);
  // A total that is too long for the middle is a row of its own.
  const rows = total === undefined && !isPaper ? Math.max(legend.rows - 1, 0) : legend.rows;
  // Without any row for the parts, nothing says how many are missing either.
  const missing = rows === 0 ? 0 : chart.parts.length - rows;
  const shown = missing > 0 ? rows - 1 : rows;
  return (
    <div className={cx(styles.sunburst, legend.isBeside && styles.beside)}>
      <svg
        className={styles.rings}
        width={diameter}
        height={diameter}
        viewBox={[-diameter / 2, -diameter / 2, diameter, diameter].join(" ")}
      >
        {arcs.map((arc) => (
          <OneArc key={arc.path.join(".")} arc={arc} />
        ))}
        {reached !== undefined && <path d={outlineOf(reached)} className={styles.current} />}
        {total !== undefined && (
          <>
            <text className={styles.total} style={{ fontSize: total }} y={-total * 0.15}>
              {chart.format.number(chart.total)}
            </text>
            <text className={styles.what} y={total * 0.95}>
              Total
            </text>
          </>
        )}
      </svg>
      {legend.rows > 0 && (
        <div className={styles.legend} style={{ lineHeight: `${String(legendRow)}px` }}>
          {chart.parts.slice(0, shown).map((part, index) => (
            <div
              key={part.key}
              className={styles.row}
              {...pathMark([index])}
              data-current={current === String(index) || undefined}
            >
              <span className={styles.key} style={{ background: tintOf(part.color, 0) }} />
              <span className={styles.name}>{part.label}</span>
              <span className={styles.value}>{chart.format.number(part.text)}</span>
              <span className={styles.share}>{part.ofWhole}</span>
            </div>
          ))}
          {missing > 0 && <div className={styles.more}>and {chart.parts.length - shown} more</div>}
          {total === undefined && (
            <div className={styles.row}>
              <span />
              <span className={styles.name}>Total</span>
              <span className={styles.value}>{chart.format.number(chart.total)}</span>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function OneArc({ arc }: { arc: Arc }) {
  const { part, path, name } = arc;
  return (
    <g className={styles.arc} {...pathMark(path)}>
      <path d={outlineOf(arc)} style={{ fill: tintOf(part.color, part.level) }} />
      {name !== undefined && (
        <text
          transform={`translate(${name.x.toFixed(2)} ${name.y.toFixed(2)}) rotate(${name.turned.toFixed(2)})`}
          style={{ fill: inkOf(part.color, part.level) }}
        >
          {part.label}
        </text>
      )}
    </g>
  );
}
