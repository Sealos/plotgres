import type { Visualization } from "../api/types";
import type { ColorSlot } from "../charts/colors";
import { defaultCombine } from "../charts/decimal";
import type { ChartSpec } from "../charts/model";

/** A chart that can be saved: its columns are names, never positions. */
export interface NamedChartSpec extends ChartSpec {
  /** Empty if none was chosen, because the chart has no use for it. */
  x: string;
  group?: string;
  compare?: string;
  latitude?: string;
  longitude?: string;
  size?: string;
  series: readonly { column: string; label?: string; color?: ColorSlot }[];
}

/** How a saved question is drawn, or undefined if it is a table. */
export function toChartSpec(saved: Visualization): NamedChartSpec | undefined {
  const { type, x_column, group_column, compare_column, combine, series } = saved;
  if (type === "table") {
    return undefined;
  }
  const format: ChartSpec["format"] = {
    numbers: saved.number_style,
    ...(saved.decimals === null ? {} : { decimals: saved.decimals }),
    prefix: saved.number_prefix,
    suffix: saved.number_suffix,
    dates: saved.date_style,
  };
  return {
    type,
    x: x_column ?? "",
    ...(group_column === null ? {} : { group: group_column }),
    ...(compare_column === null ? {} : { compare: compare_column }),
    ...(saved.latitude_column === null ? {} : { latitude: saved.latitude_column }),
    ...(saved.longitude_column === null ? {} : { longitude: saved.longitude_column }),
    ...(saved.size_column === null ? {} : { size: saved.size_column }),
    // The default differs, so without a decision it follows the type.
    ...(combine === defaultCombine(type) ? {} : { combine }),
    stacked: saved.stacked,
    ...(type === "pivot" ? { totals: saved.show_totals } : {}),
    legend: saved.show_legend,
    labels: saved.show_labels,
    xTitle: saved.x_title,
    yTitle: saved.y_title,
    ...(saved.y_min === null ? {} : { yMin: saved.y_min }),
    ...(saved.y_max === null ? {} : { yMax: saved.y_max }),
    format,
    series: series.map(({ column, label, color }) => ({
      column,
      ...(label === "" ? {} : { label }),
      ...(color === null ? {} : { color: color as ColorSlot }),
    })),
  };
}
