// Drawn on a 16 px grid with a 1.5 px line, to match the weight of the text.
const paths = {
  administration: "M2 4.5h6M12 4.5h2M2 11.5h2M8 11.5h6M10 2.5v4M6 9.5v4",
  "arrow-down": "M8 3v10M4 9l4 4 4-4",
  "arrow-up": "M8 13V3M4 7l4-4 4 4",
  archive: "M2 3h12v3H2zM3 6v7.500h10V6M6.500 9h3",
  bell: "M3 11.5c1-1 1-2.250 1-4.500a4 4 0 0 1 8 0c0 2.250 0 3.500 1 4.500zM6.500 13.750h3",
  chart: "M2.5 2v11.5H14M5 10.5l3-4 2.5 2L14 4",
  "chart-area": "M2 13.5V9.5l3.500-4 3 2.5L14 3v10.5z",
  "chart-bar": "M2 13.5h12M4 13.5V8M8 13.5V3.5M12 13.5V6",
  "chart-line": "M2 11.500 5.500 6.5l3 3L14 3.500",
  "chart-pie": "M8 2a6 6 0 1 0 6 6H8zM11 1.900A6 6 0 0 1 14.1 5H11z",
  "chart-scatter": "M3.5 11.500h.01M6 7.500h.01M9 9.500h.01M10 4.500h.01M13 6h.01M12.500 12h.01",
  check: "m3 8.5 3.5 3.5L13 4.5",
  "chevron-down": "m4 6 4 4 4-4",
  "filter": "M2.5 4.5h11M4.5 8h7M6.5 11.5h3",
  "chevron-right": "m6 4 4 4-4 4",
  close: "m3.5 3.5 9 9M12.5 3.5l-9 9",
  connections: "M2.5 4c0-1.1 2.5-2 5.5-2s5.5.900 5.5 2-2.5 2-5.5 2-5.5-.9-5.5-2v8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2V4M2.5 8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2",
  copy: "M5.5 5.5h8v8h-8zM10.5 5.5v-3h-8v8h3",
  dashboards: "M2 2.5h5v7H2zM2 12h5v1.5H2zM9.5 2.5h4.5v3.5H9.5zM9.5 8.5h4.5v5H9.5z",
  download: "M8 2.5v7.5M4.5 7 8 10.5 11.5 7M2.5 13.5h11",
  error: "M8 1.75a6.25 6.25 0 1 1 0 12.5 6.25 6.25 0 0 1 0-12.5M8 4.75v4M8 10.75v.75",
  expand: "M9.5 2.5h4v4M13.5 2.5 9 7M6.5 13.5h-4v-4M2.5 13.5 7 9",
  eye: "M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8ZM8 6a2 2 0 1 1 0 4 2 2 0 0 1 0-4",
  "eye-off": "M3.5 5.2C2.2 6.5 1.5 8 1.5 8S4 12.5 8 12.5c.9 0 1.7-.2 2.5-.6M6.5 3.7c.5-.1 1-.2 1.5-.2 4 0 6.5 4.5 6.5 4.5s-.5 1-1.5 2.1M2.5 2.5l11 11",
  figure: "M2 3h12v10H2zM5 6.500 6.500 5.500V10.500M9 6.250a1.250 1.250 0 0 1 2.500 0c0 1.250-2.500 2-2.500 4.250h2.500",
  folder: "M2 3.500h4.500L8 5h6v8H2z",
  format: "M2.5 3.5h11M5.5 6.75h8M5.5 10h5.5M2.5 13.25h8",
  history: "M2.75 8A5.25 5.25 0 1 0 4.3 4.3L2.75 5.75M2.75 2.25v3.5h3.5M8 5v3l2 1.5",
  insert: "M2 8h8M7 5l3 3-3 3M13.5 3v10",
  keyboard: "M1.500 4h13v8h-13zM4 6.500h.01M6.700 6.500h.01M9.300 6.500h.01M12 6.500h.01M5 9.500h6",
  key: "M5 5.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 0 1 0-5M7.5 8H14v2.5M11 8v2",
  link: "M6.5 9.5l3-3M7.25 4.75 8.5 3.5a2.8 2.8 0 0 1 4 4l-1.25 1.25M8.75 11.25 7.5 12.5a2.8 2.8 0 0 1-4-4l1.25-1.25",
  lock: "M3 7h10v7H3zM5.250 7V5a2.750 2.750 0 0 1 5.500 0v2M8 10v1.250",
  mail: "M2 3.500h12v9H2zM2.500 4.250 8 8.750l5.500-4.500",
  map: "M2 4l4-1.500 4 1.500 4-1.500v9.500l-4 1.500-4-1.500-4 1.500zM6 2.500v9.500M10 4v9.500",
  "materialized-view": "M2 2.5h12v11H2zM4.5 8S5.75 6 8 6s3.5 2 3.5 2-1.25 2-3.5 2-3.5-2-3.5-2",
  move: "M8 1.75v12.5M1.75 8h12.5M6.25 3.5 8 1.75 9.75 3.500M6.25 12.500 8 14.25 9.75 12.500M3.500 6.25 1.75 8 3.500 9.75M12.500 6.25 14.25 8 12.500 9.75",
  more: "M3.25 8h.01M8 8h.01M12.75 8h.01",
  panel: "M2 2.5h12v11H2zM6.25 2.5v11",
  pivot: "M2 2.5h12v11H2zM2 6.25h12M6.25 2.5v11M9 11.250h2.250V9",
  plan: "M2 2.5h5v3H2zM9 7h5v3H9zM9 11.500h5v2.5H9zM4.5 5.5v7.25H9M4.5 8.5H9",
  play: "M4.75 2.75v10.5L13 8z",
  plus: "M8 3v10M3 8h10",
  public: "M8 1.75a6.25 6.25 0 1 1 0 12.5 6.25 6.25 0 0 1 0-12.5M1.75 8h12.5M8 1.75c1.700 1.700 2.500 3.900 2.500 6.250S9.700 12.550 8 14.250C6.300 12.550 5.500 10.350 5.500 8S6.300 3.450 8 1.750",
  questions: "M2 3h12M2 6.5h6M2 10h4M2 13.5h4M9 13.5V10M11.5 13.5V7.5M14 13.5V9",
  refresh: "M13.25 8A5.25 5.25 0 1 1 11.700 4.3L13.25 5.75M13.25 2.250v3.5h-3.5",
  schema: "M2 3.500h4.500L8 5h6v8H2z",
  search: "M7 2.5a4.5 4.5 0 1 1 0 9 4.5 4.5 0 0 1 0-9M10.25 10.25 13.75 13.75",
  star: "M8 2l1.850 3.900 4.150.550-3.050 2.950.750 4.200L8 11.600l-3.700 2 .750-4.200L2 6.450l4.150-.550z",
  stop: "M4 4h8v8H4z",
  tag: "M2.500 2.500h5l6 6-5 5-6-6zM5.500 5.500h.01",
  table: "M2 2.5h12v11H2zM2 6h12M2 9.75h12M6.5 6v7.5",
  user: "M8 2a2.75 2.75 0 1 1 0 5.5A2.75 2.75 0 0 1 8 2M2.5 14c0-2.5 2.5-4 5.5-4s5.5 1.5 5.5 4",
  users: "M6 2.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 0 1 0-5M1.5 13.5c0-2.3 2-3.7 4.5-3.7s4.5 1.4 4.5 3.7M10.75 2.75a2.5 2.5 0 0 1 0 4.5M12 10.1c1.5.5 2.5 1.7 2.5 3.4",
  warning: "M8 2 14.5 13.5h-13zM8 6.25v3.5M8 11.25v.5",
} as const;

export type IconName = keyof typeof paths;

/** Decorative: the text beside it, or the label of its button, says what it means. */
export function Icon({ name, size = 16 }: { name: IconName; size?: number }) {
  return (
    <svg
      aria-hidden="true"
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth={name === "more" || name === "chart-scatter" ? 2.5 : 1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ flex: "none" }}
    >
      <path d={paths[name]} />
    </svg>
  );
}
