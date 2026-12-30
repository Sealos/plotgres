import type { RuleColor } from "../api/types";

/** The colours that mean something, for cells and for the ranges of a gauge. */
export const ruleColorNames: Record<RuleColor, string> = {
  red: "Red",
  orange: "Orange",
  green: "Green",
  blue: "Blue",
  gray: "Grey",
};
