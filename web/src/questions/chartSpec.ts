import type { Visualization } from "../api/types";
import type { GoalSpec } from "../charts/axes";
import type { ColorSlot } from "../charts/colors";
import { defaultCombine } from "../charts/decimal";
import { kindOf } from "../charts/kinds";
import type { ChartSpec } from "../charts/model";

/** A chart that can be saved: its columns are names, never positions. */
export interface NamedChartSpec extends ChartSpec {
  /** Empty if none was chosen, because the chart has no use for it. */
  x: string;
  group?: string;
  levels?: readonly string[];
  compare?: string;
  latitude?: string;
  longitude?: string;
  size?: string;
  series: readonly (ChartSpec["series"][number] & { column: string })[];
  goals?: readonly NamedGoalSpec[];
  /**
   * What the chart had before its type changed, and its type cannot show: all of the chart, and the map that it was. It is
   * never saved, so it is there until the question is left.
   */
  formerly?: { chart?: NamedChartSpec; map?: NamedChartSpec };
}

export type NamedGoalSpec = GoalSpec & { column?: string };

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
    ...(saved.level_columns.length === 0 ? {} : { levels: saved.level_columns }),
    ...(compare_column === null ? {} : { compare: compare_column }),
    ...(saved.latitude_column === null ? {} : { latitude: saved.latitude_column }),
    ...(saved.longitude_column === null ? {} : { longitude: saved.longitude_column }),
    ...(saved.size_column === null ? {} : { size: saved.size_column }),
    // The default differs, so without a decision it follows the type.
    ...(combine === defaultCombine(type) ? {} : { combine }),
    stacked: saved.stacked,
    ...(kindOf(type).totals ? { totals: saved.show_totals } : {}),
    legend: saved.show_legend,
    labels: saved.show_labels,
    xTitle: saved.x_title,
    yTitle: saved.y_title,
    ...(saved.y_min === null ? {} : { yMin: saved.y_min }),
    ...(saved.y_max === null ? {} : { yMax: saved.y_max }),
    format,
    series: series.map(({ column, label, color, as_line: asLine, right_axis: rightAxis }) => ({
      column,
      ...(label === "" ? {} : { label }),
      ...(color === null ? {} : { color: color as ColorSlot }),
      ...(asLine === true ? { asLine } : {}),
      ...(rightAxis === true ? { rightAxis } : {}),
    })),
    ...(saved.goals.length === 0
      ? {}
      : {
          goals: saved.goals.map(({ label, value, column, right_axis: rightAxis }) => ({
            ...(label === "" ? {} : { label }),
            ...(value === null ? {} : { value }),
            ...(column === null ? {} : { column }),
            ...(rightAxis ? { rightAxis } : {}),
          })),
        }),
    ...(kindOf(type).ranges && saved.ranges.length > 0
      ? { ranges: saved.ranges.map(({ from, label, color }) => ({ from, color, ...(label === "" ? {} : { label }) })) }
      : {}),
    ...(series.some(({ right_axis: isRight }) => isRight === true)
      ? {
          right: {
            title: saved.right_title,
            format: {
              numbers: saved.right_number_style,
              ...(saved.right_decimals === null ? {} : { decimals: saved.right_decimals }),
              prefix: saved.right_number_prefix,
              suffix: saved.right_number_suffix,
            },
          },
        }
      : {}),
    ...(saved.hide_events && kindOf(type).axes ? { events: false } : {}),
    ...(kindOf(type).shades ? { shading: saved.show_shading } : {}),
  };
}
