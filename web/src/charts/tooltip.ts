import styles from "./Chart.module.css";
import { nullLabel } from "./format";

export interface TooltipRow {
  color: string;
  label: string;
  value: string | null;
  /** Since the position before. */
  change?: string | undefined;
}

/**
 * Builds the tooltip from nodes, never from HTML text: names and values come from
 * the database and may contain markup.
 */
export function buildTooltip(title: string, rows: readonly TooltipRow[], note?: string): HTMLElement {
  const element = (tag: string, className: string | undefined, text: string) => {
    const node = document.createElement(tag);
    node.className = className ?? "";
    node.textContent = text;
    return node;
  };
  const root = element("div", styles.tooltip, "");
  root.append(element("div", styles.tooltipTitle, title));
  for (const { color, label, value, change } of rows) {
    const row = element("div", styles.tooltipRow, "");
    const key = element("span", styles.key, "");
    key.style.background = color;
    row.append(key, element("span", styles.tooltipLabel, label), element("strong", undefined, value ?? nullLabel));
    if (note !== undefined) {
      row.append(element("span", styles.tooltipChange, change ?? ""));
    }
    root.append(row);
  }
  if (note !== undefined) {
    root.append(element("div", styles.tooltipNote, note));
  }
  return root;
}
