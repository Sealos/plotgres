import type { IconName } from "../ui";

/**
 * What the web app has to know of a kind of visualization. Everything that differs between them, except how they are drawn, is
 * here, and nothing else lists them. internal/questions/kinds.go is the same for the server, and kinds.json has the
 * facts that the tests of both check. docs/development.md says how to add one.
 */
export interface Kind {
  name: string;
  /** Below its icon, where there is little room. */
  short: string;
  icon: IconName;
  /** What the button back from the table calls it. */
  drawnAs: string;
  /** What its `x` is called. Undefined if it has none. */
  places: string | undefined;
  /** Whether it can do without an `x`, and then shows all rows as one. */
  whole: boolean;
  /**
   * Whether its places are on the Earth. They can also be in a latitude and a longitude, and have a size. Its series are what is
   * read of a place: of any type, or none at all.
   */
  located: boolean;
  /** What the column is called that splits its values. Undefined if none can. */
  groups: string | undefined;
  /**
   * How many columns can divide its values, each inside the parts of the one before: `x`, `group` and then `levels` of a
   * ChartSpec. It is 0 if its groups are something else.
   */
  levels: number;
  /** Whether its values go from an `x` to a group, so that it needs both. */
  flows: boolean;
  /** Whether it shows another number to compare with. */
  compares: boolean;
  /** Whether the values are along a vertical axis, which can have goals. */
  axes: boolean;
  /** Whether its marks are lengths or areas, which start at zero to be compared. */
  fromZero: boolean;
  stacks: boolean;
  /** Whether some of its series can be drawn as lines instead. */
  lines: boolean;
  /** Whether some of its series can have a vertical axis of their own, on the right. */
  secondAxis: boolean;
  /** Whether its cells can be shaded by their value. */
  shades: boolean;
  /** Whether it shows one number between a lowest and a highest one, which can be divided into ranges and have one goal. */
  ranges: boolean;
  /** Whether its places have an order, so that dates among them make a time series of it. */
  inOrder: boolean;
  /** When several rows can end up in one place: always, only with groups, or never because each row has a mark of its own, or because the kind can only add them up. */
  combines: "always" | "grouped" | "never";
  totals: boolean;
  /** The columns that it always draws, by their names. */
  reads?: readonly string[];
  /** How many series are drawn at most. With groups, a kind with axes draws one. */
  series: number;
  /** How many rows are drawn at most, or 0 for all of them. */
  rows: number;
}

/** The columns of a question about who comes back, in the order of CohortColumns in internal/builder/cohort.go. SQL that returns them is drawn too. */
export const cohortColumns = ["cohort", "people_in_cohort", "periods_later", "people", "percent", "is_over"] as const;

/** Those of a question about how numbers spread, after that of its groups, in the order of BoxColumns in internal/builder/box.go. */
export const boxColumns = ["low", "q1", "median", "q3", "high", "outliers", "outlier_count", "value_count"] as const;

/** Those of a question about how often numbers occur, in the order of BinColumns in internal/builder/histogram.go. */
export const binColumns = ["bin_from", "bin_to", "value_count"] as const;

/** Those that can be told apart by their colour. */
const drawnSeries = 8;

const chart = {
  drawnAs: "chart",
  places: "Horizontal axis",
  whole: false,
  located: false,
  groups: "Group by",
  levels: 0,
  flows: false,
  compares: false,
  axes: true,
  fromZero: false,
  stacks: false,
  lines: false,
  secondAxis: false,
  shades: false,
  ranges: false,
  inOrder: true,
  combines: "grouped",
  totals: false,
  series: drawnSeries,
  rows: 0,
} as const;

/** In the order in which people choose them. */
export const kinds = {
  table: {
    ...chart,
    name: "Table",
    short: "Table",
    icon: "table",
    drawnAs: "table",
    places: undefined,
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 0,
  },
  line: { ...chart, name: "Line chart", short: "Line", icon: "chart-line", secondAxis: true },
  area: {
    ...chart,
    name: "Area chart",
    short: "Area",
    icon: "chart-area",
    fromZero: true,
    stacks: true,
    secondAxis: true,
  },
  bar: {
    ...chart,
    name: "Bar chart",
    short: "Bar",
    icon: "chart-bar",
    fromZero: true,
    stacks: true,
    lines: true,
    secondAxis: true,
  },
  pie: {
    ...chart,
    name: "Pie chart",
    short: "Pie",
    icon: "chart-pie",
    places: "Slices",
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
  },
  treemap: {
    ...chart,
    name: "Treemap",
    short: "Treemap",
    icon: "chart-treemap",
    drawnAs: "treemap",
    places: "Areas",
    groups: "Split by",
    levels: 2,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
  },
  sunburst: {
    ...chart,
    name: "Sunburst",
    short: "Sunburst",
    icon: "chart-sunburst",
    drawnAs: "sunburst",
    places: "First ring",
    groups: "Second ring",
    levels: 4,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
  },
  scatter: { ...chart, name: "Scatter chart", short: "Scatter", icon: "chart-scatter", combines: "never" },
  kpi: {
    ...chart,
    name: "KPI card",
    short: "KPI",
    icon: "figure",
    drawnAs: "KPI card",
    places: undefined,
    groups: undefined,
    compares: true,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
    rows: 1,
  },
  pivot: {
    ...chart,
    name: "Pivot table",
    short: "Pivot",
    icon: "pivot",
    drawnAs: "pivot table",
    places: "Rows",
    groups: "Columns",
    axes: false,
    shades: true,
    combines: "always",
    totals: true,
    series: Infinity,
  },
  map: {
    ...chart,
    name: "Map",
    short: "Map",
    icon: "map",
    drawnAs: "map",
    places: "Places",
    located: true,
    groups: "Colour by",
    axes: false,
    inOrder: false,
    combines: "never",
    series: Infinity,
  },
  cohort: {
    ...chart,
    name: "Cohorts",
    short: "Cohorts",
    icon: "cohort",
    drawnAs: "cohorts",
    places: undefined,
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
    reads: cohortColumns,
  },
  funnel: {
    ...chart,
    name: "Funnel",
    short: "Funnel",
    icon: "chart-funnel",
    drawnAs: "funnel",
    places: "Steps",
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
  },
  gauge: {
    ...chart,
    name: "Gauge",
    short: "Gauge",
    icon: "chart-gauge",
    drawnAs: "gauge",
    places: undefined,
    groups: undefined,
    axes: false,
    ranges: true,
    inOrder: false,
    combines: "never",
    series: 1,
    rows: 1,
  },
  boxplot: {
    ...chart,
    name: "Box plot",
    short: "Boxes",
    icon: "chart-box",
    drawnAs: "box plot",
    places: "Boxes",
    whole: true,
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 0,
    reads: boxColumns,
  },
  histogram: {
    ...chart,
    name: "Histogram",
    short: "Histogram",
    icon: "chart-histogram",
    drawnAs: "histogram",
    places: undefined,
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 0,
    reads: binColumns,
  },
  sankey: {
    ...chart,
    name: "Sankey diagram",
    short: "Sankey",
    icon: "chart-sankey",
    drawnAs: "Sankey diagram",
    places: "From",
    groups: "To",
    flows: true,
    axes: false,
    inOrder: false,
    combines: "never",
    series: 1,
  },
  waterfall: {
    ...chart,
    name: "Waterfall chart",
    short: "Waterfall",
    icon: "chart-waterfall",
    places: "Steps",
    groups: undefined,
    axes: false,
    fromZero: true,
    combines: "never",
    totals: true,
    series: 1,
  },
  regions: {
    ...chart,
    name: "Map of regions",
    short: "Regions",
    icon: "globe",
    drawnAs: "map",
    places: "Countries",
    groups: undefined,
    axes: false,
    inOrder: false,
    combines: "always",
    series: 1,
  },
} as const satisfies Record<string, Kind>;

export type VisualizationType = keyof typeof kinds;
/** A table shows the result as it is. Everything else is a chart. */
export type ChartType = Exclude<VisualizationType, "table">;

/** How many levels it can have after `x` and `group`. */
export const moreLevels = (type: VisualizationType) => Math.max(kindOf(type).levels - 2, 0);

/** How many goals a kind can have. The same as in internal/questions/axes.go. */
export const mostGoals = (type: VisualizationType) => (kindOf(type).axes ? 4 : kindOf(type).ranges ? 1 : 0);
export const kindOf = (type: VisualizationType): Kind => kinds[type];
export const visualizationTypes = Object.keys(kinds) as readonly VisualizationType[];
export const chartTypes = visualizationTypes.filter((type) => type !== "table");
