import { use, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { useTheme } from "../theme/theme";
import type { Position } from "./geometry";
import styles from "./Map.module.css";
import { MapBackgroundContext, type Tiles } from "./mapBackground";
import { MapMemoryContext, type MapView } from "./mapMemory";
import type { MapChart, MapPlace } from "./mapModel";
import {
  closest,
  knownOutlines,
  largestRadius,
  loadOutlines,
  mostWords,
  type Outlines,
  placeCount,
  radiusOfMany,
  smallestRadius,
} from "./mapParts";
import { PaperContext, waitingMark } from "./paper";
import { ShownContext } from "./shown";

/** A point of the world, whose width and height are 1. */
interface Point {
  x: number;
  y: number;
}

/** The projection of Leaflet and of its pictures. */
export function project([latitude, longitude]: Position): Point {
  const sine = Math.sin((Math.min(Math.max(latitude, -85.0511287798), 85.0511287798) * Math.PI) / 180);
  return { x: (longitude + 180) / 360, y: 0.5 - Math.log((1 + sine) / (1 - sine)) / (4 * Math.PI) };
}

interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

function boxOf(positions: Iterable<Position>): Box | undefined {
  const box = { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity };
  for (const position of positions) {
    const { x, y } = project(position);
    box.left = Math.min(box.left, x);
    box.right = Math.max(box.right, x);
    box.top = Math.min(box.top, y);
    box.bottom = Math.max(box.bottom, y);
  }
  return box.left <= box.right ? box : undefined;
}

function* positionsOf(places: readonly MapPlace[]): Generator<Position> {
  for (const {
    shapes: { points, lines, areas },
    main,
  } of places) {
    if (main !== undefined) {
      yield* main;
      continue;
    }
    yield* points;
    for (const line of lines) {
      yield* line;
    }
    for (const [outline = []] of areas) {
      yield* outline;
    }
  }
}

/** Where the world is on a drawing: how wide all of it would be, and what is at its left and its top. */
export interface Frame extends Point {
  scale: number;
}

const tileSize = 256;
const furthest = tileSize * 2 ** 19;

/** Shows what the screen shows, or else all places. Nothing of it is cut, whatever the shape of the drawing is. */
export function frameOf(
  places: readonly MapPlace[],
  view: MapView["bounds"],
  hasTiles: boolean,
  width: number,
  height: number,
): Frame {
  const box = (view === undefined ? undefined : boxOf(view)) ??
    boxOf(positionsOf(places)) ?? { left: 0, top: 0.2, right: 1, bottom: 0.7 };
  const margin = view === undefined ? largestRadius + 4 : 0;
  const isSingle = view === undefined && Math.max(box.right - box.left, box.bottom - box.top) < 1e-6;
  const most = isSingle ? tileSize * 2 ** (hasTiles ? closest.tiles : closest.outlines) : furthest;
  const fitting = (size: number, extent: number) =>
    extent === 0 ? Infinity : Math.max(size - 2 * margin, size / 4) / extent;
  const scale = Math.min(fitting(width, box.right - box.left), fitting(height, box.bottom - box.top), most);
  return {
    scale,
    x: (box.left + box.right) / 2 - width / scale / 2,
    y: (box.top + box.bottom) / 2 - height / scale / 2,
  };
}

/** The pictures that cover a drawing. */
export function tilesOf(url: string, { scale, x, y }: Frame, width: number, height: number) {
  const zoom = Math.min(Math.max(Math.ceil(Math.log2(scale / tileSize)), 0), 19);
  const count = 2 ** zoom;
  const size = scale / count;
  const found: { href: string; left: number; top: number; size: number }[] = [];
  for (let row = Math.max(Math.floor(y * count), 0); row < Math.min((y + height / scale) * count, count); row++) {
    for (let column = Math.floor(x * count); column < (x + width / scale) * count; column++) {
      const values: Record<string, string> = {
        z: String(zoom),
        x: String(((column % count) + count) % count),
        y: String(row),
        r: "",
      };
      found.push({
        href: url.replace(/\{(\w)\}/g, (whole, name: string) => values[name] ?? whole),
        left: (column / count - x) * scale,
        top: (row / count - y) * scale,
        size,
      });
    }
  }
  return found;
}

/** Loads a picture in a way that a canvas may be saved with it. Not every server allows that. */
export function loadForCanvas(href: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.crossOrigin = "anonymous";
    image.onload = () => {
      resolve(image);
    };
    image.onerror = () => {
      reject(new Error("The picture could not be loaded"));
    };
    image.src = href;
  });
}

const digits = (value: number) => String(Math.round(value * 10) / 10);

/** Lines as a path, without those that are far out of the drawing. */
function pathOf(
  lines: readonly (readonly Position[])[],
  { scale, x, y }: Frame,
  width: number,
  height: number,
  isClosed: boolean,
): string {
  return lines
    .map((line) => {
      const points = line.map((position) => {
        const at = project(position);
        return { x: (at.x - x) * scale, y: (at.y - y) * scale };
      });
      const isOut =
        points.every((point) => point.x < 0) ||
        points.every((point) => point.y < 0) ||
        points.every((point) => point.x > width) ||
        points.every((point) => point.y > height);
      return isOut
        ? ""
        : `M${points.map((point) => `${digits(point.x)} ${digits(point.y)}`).join("L")}${isClosed ? "Z" : ""}`;
    })
    .join("");
}

/**
 * A map for a sheet of paper or a picture: one SVG without Leaflet, which is drawn at once, stays sharp and gets larger with
 * its sheet.
 */
export function PaperMap({ chart, hidden, label }: { chart: MapChart; hidden: ReadonlySet<string>; label: string }) {
  const paper = use(PaperContext);
  const shown = use(ShownContext);
  const memory = use(MapMemoryContext);
  const loadBackground = use(MapBackgroundContext);
  const [tiles, setTiles] = useState<Tiles | null | undefined>(() =>
    chart.base === undefined ? shown?.read().tiles : null,
  );
  const [outlines, setOutlines] = useState<Outlines | undefined>(() => chart.base ?? knownOutlines());
  const [view] = useState(() => memory?.read()?.bounds);
  const [width, setWidth] = useState(0);
  const [loaded, setLoaded] = useState(0);
  const container = useRef<HTMLDivElement>(null);
  const isPicture = paper?.kind === "picture";
  const theme = useTheme();
  const height = paper?.height ?? 300;
  useLayoutEffect(() => {
    setWidth(container.current?.clientWidth ?? 0);
  }, []);

  useEffect(() => {
    let isGone = false;
    if (tiles === undefined) {
      void loadBackground().then((found) => {
        if (!isGone) {
          setTiles(found);
        }
      });
    } else if (tiles === null && outlines === undefined) {
      void loadOutlines().then((found) => {
        if (!isGone) {
          setOutlines(found);
        }
      });
    }
    return () => {
      isGone = true;
    };
  }, [tiles, outlines, loadBackground]);

  const places = useMemo(() => chart.places.filter(({ group }) => !hidden.has(group.key)), [chart, hidden]);
  const hasTiles = tiles !== undefined && tiles !== null;
  const frame = useMemo(
    () => frameOf(chart.places, view, hasTiles, Math.max(width, 1), height),
    [chart, view, hasTiles, width, height],
  );
  const pictures = useMemo(
    () => (hasTiles && width > 0 ? tilesOf(tiles.url, frame, width, height) : []),
    [hasTiles, tiles, frame, width, height],
  );
  // A server that does not allow copies leaves a picture with the outlines.
  const first = pictures[0]?.href;
  const [allowed, setAllowed] = useState<string>();
  useEffect(() => {
    if (!isPicture || first === undefined) {
      return;
    }
    let isGone = false;
    loadForCanvas(first).then(
      () => {
        if (!isGone) {
          setAllowed(first);
        }
      },
      () => {
        if (!isGone) {
          setTiles(null);
        }
      },
    );
    return () => {
      isGone = true;
    };
  }, [isPicture, first]);

  const isWaiting =
    tiles === undefined ||
    (tiles === null ? outlines === undefined : loaded < pictures.length || (isPicture && allowed !== first));
  const isSized = chart.places.some(({ size }) => size !== undefined);
  const radius = radiusOfMany(places.length);
  const order = ({ shapes, size = 0 }: MapPlace) =>
    shapes.areas.length > 0 ? 0 : shapes.lines.length > 0 ? 1 : 3 - size;
  const colorOf = ({ group }: MapPlace) => `var(--chart-${String(group.color)})`;
  const path = (lines: readonly (readonly Position[])[], isClosed: boolean) =>
    pathOf(lines, frame, width, height, isClosed);
  const done = () => {
    setLoaded((count) => count + 1);
  };
  return (
    <div
      ref={container}
      {...(isWaiting ? waitingMark : {})}
      className={styles.paper}
      data-theme={isPicture ? theme : "light"}
    >
      {width > 0 && (
        <svg
          role="img"
          aria-label={`${label}, ${placeCount(places.length)}`}
          viewBox={`0 0 ${String(width)} ${String(height)}`}
        >
          {pictures.map(({ href, left, top, size }, index) => (
            <image
              key={`${String(index)} ${href}`}
              href={href}
              x={left}
              y={top}
              width={size + 0.5}
              height={size + 0.5}
              onLoad={done}
              onError={done}
            />
          ))}
          {tiles === null && outlines !== undefined && (
            <>
              <path
                d={path(outlines.land, true)}
                style={{ fill: "var(--map-land)", stroke: "var(--map-border)", strokeWidth: 0.75 }}
              />
              <path
                d={path(outlines.borders, false)}
                style={{ fill: "none", stroke: "var(--map-border)", strokeWidth: 0.75 }}
              />
            </>
          )}
          {[...places]
            .sort((a, b) => order(a) - order(b))
            .map((place, index) => {
              const { shapes, size = 0.2 } = place;
              const color = colorOf(place);
              return (
                <g key={index}>
                  {shapes.areas.length > 0 && (
                    <path
                      d={path(shapes.areas.flat(), true)}
                      style={
                        chart.base === undefined
                          ? { fill: color, fillOpacity: 0.7, fillRule: "evenodd", stroke: color, strokeWidth: 1.5 }
                          : { fill: color, fillRule: "evenodd", stroke: "var(--color-surface)", strokeWidth: 0.75 }
                      }
                    />
                  )}
                  {shapes.lines.length > 0 && (
                    <path
                      d={path(shapes.lines, false)}
                      style={{
                        fill: "none",
                        stroke: color,
                        strokeWidth: isSized ? 1.5 + 8 * size : 3,
                        strokeOpacity: 0.9,
                      }}
                    />
                  )}
                  {shapes.points.map((position, point) => {
                    const at = project(position);
                    return (
                      <circle
                        key={point}
                        cx={digits((at.x - frame.x) * frame.scale)}
                        cy={digits((at.y - frame.y) * frame.scale)}
                        r={isSized ? smallestRadius + (largestRadius - smallestRadius) * size : radius}
                        style={{
                          fill: color,
                          fillOpacity: 0.85,
                          stroke: "var(--color-surface)",
                          strokeWidth: places.length > 1000 ? 0.5 : 1,
                        }}
                      />
                    );
                  })}
                </g>
              );
            })}
        </svg>
      )}
      {chart.words !== undefined && places.length > 0 && (
        <p
          className={styles.words}
        >{`${chart.words.slice(0, mostWords).join(" · ")}${chart.words.length > mostWords ? ` · and ${(chart.words.length - mostWords).toLocaleString("en")} more` : ""}`}</p>
      )}
      <p className={styles.sources}>
        {tiles === null ? "Natural Earth" : tiles?.makers.map(({ text }) => text).join(", ")}
      </p>
    </div>
  );
}
