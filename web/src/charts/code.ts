import type { VisualizationType } from "./kinds";

/** The parts that draw a chart. Their code is large, so it is loaded only where there is such a chart. */
export const loadCanvas = () => import("./ChartCanvas");
export const loadMap = () => import("./MapCanvas");
export const loadBoxes = () => import("./Boxes");
export const loadFunnel = () => import("./Funnel");
export const loadSankey = () => import("./Sankey");
export const loadGauge = () => import("./Gauge");
export const loadTreemap = () => import("./Treemap");
export const loadSunburst = () => import("./Sunburst");

/**
 * The part that draws each kind. Bars are missing: many are a list that needs no canvas, which only their rows tell, see
 * areLying. So are tables: their code is small, and to load it early made no page quicker. The others that are missing are
 * drawn by the code of the page.
 */
const partOf: Partial<Record<VisualizationType, () => Promise<unknown>>> = {
  line: loadCanvas,
  area: loadCanvas,
  pie: loadCanvas,
  scatter: loadCanvas,
  map: loadMap,
  regions: loadMap,
  boxplot: loadBoxes,
  funnel: loadFunnel,
  histogram: loadCanvas,
  waterfall: loadCanvas,
  gauge: loadGauge,
  sankey: loadSankey,
  treemap: loadTreemap,
  sunburst: loadSunburst,
};

/** Loads what these kinds need while their rows are still on the way. The chart itself says so if it cannot be loaded. */
export function loadAhead(types: Iterable<VisualizationType>) {
  for (const type of new Set(types)) {
    partOf[type]?.().catch(() => undefined);
  }
}
