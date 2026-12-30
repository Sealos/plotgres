import "leaflet/dist/leaflet.css";

import L from "leaflet";
import { Fragment, use, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { useColors, useTheme } from "../theme/theme";
import { Button, IconButton } from "../ui";
import styles from "./Map.module.css";
import { closest, largestRadius, loadOutlines, placeCount, radiusOfMany, smallestRadius } from "./mapParts";
import { MapBackgroundContext, type Tiles } from "./mapBackground";
import { MapMemoryContext } from "./mapMemory";
import type { MapChart, MapPlace } from "./mapModel";
import { PaperContext } from "./paper";
import { PaperMap } from "./PaperMap";
import { PartContext, pointBelow } from "./part";
import { colorReader } from "./readColors";
import { ShownContext } from "./shown";

interface Drawn {
  place: MapPlace;
  layers: L.Path[];
}

const reducesMotion = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;
/** Fingers scroll the page. Two of them move the map. */
const isTouched = () => window.matchMedia("(pointer: coarse)").matches;

/** What Leaflet 1.9 has and does not declare. */
interface CanvasInternals {
  _ctx?: CanvasRenderingContext2D;
  _redraw: () => void;
}
interface MapInternals {
  _animatingZoom?: boolean;
  scrollWheelZoom: { _timer?: number };
}

const { _redraw: redraw } = L.Canvas.prototype as unknown as CanvasInternals;
/** Leaflet can lose count of the frames that it asked for, and then one comes after the canvas is gone. */
const LastingCanvas = L.Canvas.extend({
  _redraw(this: CanvasInternals) {
    if (this._ctx !== undefined) {
      redraw.call(this);
    }
  },
}) as unknown as new (options: L.RendererOptions) => L.Canvas;

/** Removes a map with what it still wants to do later: Leaflet leaves the end of a zoom and a turn of the wheel to timers that go on. */
function takeDown(map: L.Map) {
  const internals = map as unknown as MapInternals;
  window.clearTimeout(internals.scrollWheelZoom._timer);
  internals._animatingZoom = false;
  map.remove();
}

/** Draws places in the order in which they can be clicked: areas below lines, and large points below small ones. */
function layersOf({ shapes, size = 0.2 }: MapPlace, renderer: L.Renderer, isSized: boolean, radius: number): L.Path[] {
  const layers: L.Path[] = [];
  if (shapes.areas.length > 0) {
    layers.push(L.polygon(shapes.areas, { renderer, weight: 1.5 }));
  }
  if (shapes.lines.length > 0) {
    layers.push(L.polyline(shapes.lines, { renderer, weight: isSized ? 1.5 + 8 * size : 3 }));
  }
  for (const point of shapes.points) {
    layers.push(
      L.circleMarker(point, {
        renderer,
        radius: isSized ? smallestRadius + (largestRadius - smallestRadius) * size : radius,
      }),
    );
  }
  return layers;
}

function boundsOf(places: readonly MapPlace[]): L.LatLngBounds {
  const bounds = L.latLngBounds([]);
  for (const {
    shapes: { points, lines, areas },
    main,
  } of places) {
    if (main !== undefined) {
      main.forEach((position) => {
        bounds.extend(position);
      });
      continue;
    }
    for (const position of points) {
      bounds.extend(position);
    }
    for (const line of [...lines, ...areas.flatMap(([outline = []]) => [outline])]) {
      for (const position of line) {
        bounds.extend(position);
      }
    }
  }
  return bounds;
}

interface MapCanvasProps {
  chart: MapChart;
  /** The keys of the groups that are switched off. */
  hidden: ReadonlySet<string>;
  label: string;
}

/** A map. Only Chart.tsx imports it, lazily. */
export default function MapCanvas(props: MapCanvasProps) {
  return use(PaperContext) === undefined ? <ScreenMap {...props} /> : <PaperMap {...props} />;
}

/** The part of a map that needs Leaflet. */
function ScreenMap({ chart, hidden, label }: MapCanvasProps) {
  const container = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map>(undefined);
  const drawn = useRef<Drawn[]>([]);
  /** Whether a person moved the map. Until then it shows all places. */
  const moved = useRef(false);
  const theme = useTheme();
  const colors = useColors();
  const loadBackground = use(MapBackgroundContext);
  const memory = use(MapMemoryContext);
  const shown = use(ShownContext);
  const handler = use(PartContext);
  const [tiles, setTiles] = useState<Tiles | null>();
  const { base } = chart;
  const hasBase = base !== undefined;
  const visible = useMemo(() => chart.places.filter(({ group }) => !hidden.has(group.key)), [chart, hidden]);
  /** What the details go through: all places, or those under the pointer. */
  const [chosen, setChosen] = useState<{ among: readonly MapPlace[]; place: MapPlace }>();
  const among = useMemo(() => {
    const shown = new Set(visible);
    return chosen?.among.filter((place) => shown.has(place)) ?? [];
  }, [chosen, visible]);
  // One that is switched off, or was replaced by new data, is not shown any more.
  const selected = chosen !== undefined && among.includes(chosen.place) ? chosen.place : undefined;
  const isSized = chart.places.some(({ size }) => size !== undefined);

  const fit = useCallback(() => {
    const element = map.current;
    const bounds = boundsOf(chart.places);
    if (element === undefined || !bounds.isValid()) {
      return;
    }
    const isSingle = bounds.getNorthEast().distanceTo(bounds.getSouthWest()) < 100;
    const maxZoom = isSingle ? (tiles === null || tiles === undefined ? closest.outlines : closest.tiles) : undefined;
    element.fitBounds(bounds, { padding: [24, 24], animate: false, ...(maxZoom === undefined ? {} : { maxZoom }) });
    moved.current = false;
  }, [chart, tiles]);
  const latestFit = useRef(fit);
  useLayoutEffect(() => {
    latestFit.current = fit;
  });

  useEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    const animate = !reducesMotion();
    const kept = memory?.read();
    moved.current = kept !== undefined;
    const created = L.map(element, {
      attributionControl: false,
      center: kept?.center ?? [20, 0],
      zoom: kept?.zoom ?? 1,
      zoomSnap: 0.25,
      zoomDelta: 1,
      minZoom: 0,
      maxZoom: 19,
      zoomAnimation: animate,
      fadeAnimation: animate,
      inertia: animate,
      dragging: !isTouched(),
      // The wheel scrolls the page, until somebody uses the map.
      scrollWheelZoom: false,
      worldCopyJump: false,
    });
    map.current = created;
    created.createPane("outlines").style.zIndex = "250";
    const wheel = (isOn: boolean) => () => {
      created.scrollWheelZoom[isOn ? "enable" : "disable"]();
    };
    created.on("focus click", wheel(true)).on("blur", wheel(false));
    // Those that a person causes. fitBounds has none of them.
    const move = (event: { type: string }) => {
      moved.current ||= event.type !== "wheel" || created.scrollWheelZoom.enabled();
    };
    created.on("dragstart", move);
    for (const name of ["wheel", "keydown", "dblclick", "touchmove"]) {
      element.addEventListener(name, move, { passive: true });
    }
    // On the way down, because the buttons stop it there.
    element.querySelector(".leaflet-control-zoom")?.addEventListener("click", move, { capture: true });
    // Between whole levels, the pictures are stretched, and thin lines appear where they meet. See Map.module.css.
    const noteZoom = () => {
      element.toggleAttribute("data-stretched", created.getZoom() % 1 !== 0);
    };
    created.on("zoomend", noteZoom);
    noteZoom();
    const observer = new ResizeObserver(() => {
      created.invalidateSize({ animate: false });
      if (!moved.current) {
        latestFit.current();
      }
    });
    observer.observe(element);
    const keep = () => {
      const [{ lat, lng }, bounds] = [created.getCenter(), created.getBounds()];
      memory?.keep(
        !moved.current
          ? undefined
          : {
              center: [lat, lng],
              zoom: created.getZoom(),
              bounds: [
                [bounds.getSouth(), bounds.getWest()],
                [bounds.getNorth(), bounds.getEast()],
              ],
            },
      );
    };
    // Paper and pictures show the same part while the map is still here.
    created.on("moveend", keep);
    return () => {
      observer.disconnect();
      created.off("moveend", keep);
      keep();
      takeDown(created);
      map.current = undefined;
    };
  }, [memory]);

  useEffect(() => {
    let isGone = false;
    void (hasBase ? Promise.resolve(null) : loadBackground()).then((found) => {
      if (!isGone) {
        setTiles(found);
        shown?.keep({ tiles: found });
      }
    });
    return () => {
      isGone = true;
    };
  }, [loadBackground, hasBase, shown]);

  // What is below the places.
  useEffect(() => {
    const element = map.current;
    if (element === undefined || tiles === undefined) {
      return;
    }
    if (tiles !== null) {
      const layer = L.tileLayer(tiles.url, { maxZoom: 19, className: styles.tiles ?? "" }).addTo(element);
      return () => {
        layer.remove();
      };
    }
    const { read, done } = colorReader(element.getContainer());
    const [land, border] = [read("--map-land"), read("--map-border")];
    done();
    let layer: L.LayerGroup | undefined;
    let isGone = false;
    void (base === undefined ? loadOutlines() : Promise.resolve(base)).then((outlines) => {
      if (isGone) {
        return;
      }
      const renderer = new LastingCanvas({ pane: "outlines", padding: 0.3 });
      const common = { renderer, interactive: false, pane: "outlines" };
      layer = L.layerGroup([
        L.polygon(
          outlines.land.map((line) => [line]),
          { ...common, color: border, weight: 0.75, fillColor: land, fillOpacity: 1 },
        ),
        L.polyline([...outlines.borders], { ...common, color: border, weight: 0.75 }),
      ]).addTo(element);
    });
    return () => {
      isGone = true;
      layer?.remove();
    };
  }, [tiles, base, colors]);

  // The places.
  useEffect(() => {
    const element = map.current;
    if (element === undefined) {
      return;
    }
    const renderer = new LastingCanvas({ padding: 0.3, tolerance: isTouched() ? 10 : 4 });
    // Many points would hide each other.
    const radius = radiusOfMany(visible.length);
    const order = ({ shapes, size = 0 }: MapPlace) =>
      shapes.areas.length > 0 ? 0 : shapes.lines.length > 0 ? 1 : 3 - size;
    const all = [...visible]
      .sort((a, b) => order(a) - order(b))
      .map((place) => ({ place, layers: layersOf(place, renderer, isSized, radius) }));
    drawn.current = all;
    const group = L.layerGroup(all.flatMap(({ layers }) => layers));
    for (const { place, layers } of all) {
      for (const layer of layers) {
        layer.on("click", (event: L.LeafletMouseEvent) => {
          L.DomEvent.stopPropagation(event);
          element.getContainer().focus({ preventScroll: true });
          element.scrollWheelZoom.enable();
          const here = placesAt(element, all, event.containerPoint);
          setChosen({ among: here.includes(place) ? here : [place], place });
        });
        // Text only: a tooltip would take a string for HTML.
        const name = () => {
          const text = document.createElement("span");
          text.textContent = chart.describe(place)[0]?.value ?? "";
          return text;
        };
        layer.bindTooltip(name, { sticky: true, direction: "top", opacity: 1, className: styles.tooltip ?? "" });
      }
    }
    const close = () => {
      setChosen(undefined);
    };
    element.on("click", close);
    group.addTo(element);
    return () => {
      element.off("click", close);
      group.remove();
      renderer.remove();
    };
  }, [chart, visible, isSized]);

  // Their colours, which also say what is chosen.
  useEffect(() => {
    const element = map.current;
    if (element === undefined) {
      return;
    }
    const { read, done } = colorReader(element.getContainer());
    const known = new Map<string, string>();
    const colorOf = (name: string) => {
      const color = known.get(name) ?? read(name);
      known.set(name, color);
      return color;
    };
    const [surface, text] = [colorOf("--color-surface"), colorOf("--color-text")];
    for (const { place, layers } of drawn.current) {
      const color = colorOf(`--chart-${String(place.group.color)}`);
      const isChosen = place === selected;
      for (const layer of layers) {
        if (layer instanceof L.CircleMarker) {
          layer.setStyle({
            color: isChosen ? text : surface,
            weight: isChosen ? 3 : drawn.current.length > 1000 ? 0.5 : 1,
            fillColor: color,
            fillOpacity: 0.85,
          });
        } else if (layer instanceof L.Polygon) {
          // Neighbours of the same colour need a line between them, and nothing below them matters.
          layer.setStyle({
            color: isChosen ? text : hasBase ? surface : color,
            weight: isChosen ? 3 : hasBase ? 1 : 1.5,
            fillColor: color,
            fillOpacity: hasBase ? 1 : 0.7,
          });
        } else {
          layer.setStyle({ color: isChosen ? text : color, opacity: 0.9 });
        }
        if (isChosen) {
          layer.bringToFront();
        }
      }
    }
    done();
  }, [chart, visible, isSized, selected, colors, hasBase]);

  // New data leaves the map where a person moved it, unless nothing of it would be seen.
  useEffect(() => {
    const element = map.current;
    const bounds = boundsOf(chart.places);
    if (!moved.current || (bounds.isValid() && element?.getBounds().intersects(bounds) !== true)) {
      fit();
    }
  }, [fit, chart]);

  /** Shows the place before or after the chosen one, or the first. */
  const step = (by: number, places: readonly MapPlace[]) => {
    const from = selected === undefined ? -1 : places.indexOf(selected);
    const place = places[(from + by + places.length) % places.length];
    const element = map.current;
    if (place === undefined || element === undefined) {
      return;
    }
    setChosen({ among: places, place });
    const bounds = boundsOf([place]);
    if (!element.getBounds().contains(bounds)) {
      moved.current = true;
      element.panTo(bounds.getCenter(), { animate: !reducesMotion() });
    }
  };
  const described = selected === undefined ? undefined : chart.describe(selected);

  return (
    <div className={styles.map} data-theme={theme}>
      <div
        ref={container}
        className={styles.canvas}
        role="application"
        aria-roledescription="map"
        aria-label={`${label}, ${placeCount(visible.length)}. The arrow keys move the map, plus and minus zoom.`}
      />
      <div className={styles.tools}>
        <IconButton icon="show-all" label="Show all places" onClick={fit} />
        {/* It stays when it was pressed, so that the keyboard does not lose its place. */}
        {visible.length > 0 && (
          <IconButton
            icon="chevron-right"
            label="Go through the places"
            onClick={() => {
              step(1, visible);
            }}
          />
        )}
      </div>
      <div className={styles.details}>
        {selected !== undefined && (
          <div className={styles.steps}>
            {among.length > 1 && (
              <>
                <IconButton
                  icon="chevron-right"
                  className={styles.back ?? ""}
                  label="Previous place"
                  onClick={() => {
                    step(-1, among);
                  }}
                />
                <span>{`${(among.indexOf(selected) + 1).toLocaleString("en")} of ${among.length.toLocaleString("en")}`}</span>
                <IconButton
                  icon="chevron-right"
                  label="Next place"
                  onClick={() => {
                    step(1, among);
                  }}
                />
              </>
            )}
            <IconButton
              icon="close"
              label="Close the details"
              onClick={() => {
                setChosen(undefined);
                container.current?.focus({ preventScroll: true });
              }}
            />
          </div>
        )}
        {/* Always there, so that screen readers notice what comes into it. */}
        <div aria-live="polite">
          {described !== undefined && (
            <dl>
              {described.map(({ label: name, value }, index) => (
                <div key={index}>
                  <dt>{name}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          )}
        </div>
        {selected !== undefined && described !== undefined && handler !== undefined && (
          <Button
            onClick={(event) => {
              handler.choose(
                { ...chart.partOf(selected), label: described[0]?.value ?? "" },
                pointBelow(event.currentTarget),
              );
            }}
          >
            {handler.action}
          </Button>
        )}
      </div>
      <p className={styles.makers}>
        <a href="https://leafletjs.com" target="_blank" rel="noreferrer">
          Leaflet
        </a>
        {tiles === null && (
          <>
            ,{" "}
            <a href="https://www.naturalearthdata.com" target="_blank" rel="noreferrer">
              Natural Earth
            </a>
          </>
        )}
        {tiles?.makers.map(({ text, href }, index) => (
          <Fragment key={index}>
            ,{" "}
            {href === undefined ? (
              text
            ) : (
              <a href={href} target="_blank" rel="noreferrer">
                {text}
              </a>
            )}
          </Fragment>
        ))}
      </p>
    </div>
  );
}

/** The points under the pointer, with the one on top first. Many can be in the same place. */
function placesAt(map: L.Map, all: readonly Drawn[], at: L.Point): MapPlace[] {
  return all
    .filter(({ layers }) =>
      layers.some(
        (layer) =>
          layer instanceof L.CircleMarker &&
          map.latLngToContainerPoint(layer.getLatLng()).distanceTo(at) <= layer.getRadius() + 2,
      ),
    )
    .map(({ place }) => place)
    .reverse();
}
