// Drawn on a 16 px grid with a 1.5 px line, to match the weight of the text.
const paths = {
  administration: "M2 4.5h6M12 4.5h2M2 11.5h2M8 11.5h6M10 2.5v4M6 9.5v4",
  chart: "M2.5 2v11.5H14M5 10.5l3-4 2.5 2L14 4",
  check: "m3 8.5 3.5 3.5L13 4.5",
  "chevron-down": "m4 6 4 4 4-4",
  close: "m3.5 3.5 9 9M12.5 3.5l-9 9",
  connections: "M2.5 4c0-1.1 2.5-2 5.5-2s5.5.900 5.5 2-2.5 2-5.5 2-5.5-.9-5.5-2v8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2V4M2.5 8c0 1.1 2.5 2 5.5 2s5.5-.9 5.5-2",
  copy: "M5.5 5.5h8v8h-8zM10.5 5.5v-3h-8v8h3",
  dashboards: "M2 2.5h5v7H2zM2 12h5v1.5H2zM9.5 2.5h4.5v3.5H9.5zM9.5 8.5h4.5v5H9.5z",
  error: "M8 1.75a6.25 6.25 0 1 1 0 12.5 6.25 6.25 0 0 1 0-12.5M8 4.75v4M8 10.75v.75",
  expand: "M9.5 2.5h4v4M13.5 2.5 9 7M6.5 13.5h-4v-4M2.5 13.5 7 9",
  eye: "M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8ZM8 6a2 2 0 1 1 0 4 2 2 0 0 1 0-4",
  "eye-off": "M3.5 5.2C2.2 6.5 1.5 8 1.5 8S4 12.5 8 12.5c.9 0 1.7-.2 2.5-.6M6.5 3.7c.5-.1 1-.2 1.5-.2 4 0 6.5 4.5 6.5 4.5s-.5 1-1.5 2.1M2.5 2.5l11 11",
  more: "M3.25 8h.01M8 8h.01M12.75 8h.01",
  plus: "M8 3v10M3 8h10",
  questions: "M2 3h12M2 6.5h6M2 10h4M2 13.5h4M9 13.5V10M11.5 13.5V7.5M14 13.5V9",
  table: "M2 2.5h12v11H2zM2 6h12M2 9.75h12M6.5 6v7.5",
  user: "M8 2a2.75 2.75 0 1 1 0 5.5A2.75 2.75 0 0 1 8 2M2.5 14c0-2.5 2.5-4 5.5-4s5.5 1.5 5.5 4",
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
      strokeWidth={name === "more" ? 2.5 : 1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ flex: "none" }}
    >
      <path d={paths[name]} />
    </svg>
  );
}
