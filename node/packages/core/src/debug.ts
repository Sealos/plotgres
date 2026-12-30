/*
 * The variable DEBUG, as people know it from the package `debug`: names separated by commas or spaces, with `*` for
 * anything, and `-` in front of those that it leaves out.
 */

/** Plotgres has only one name. The second one is for patterns such as `plotgres:*`. */
const own = ["plotgres", "plotgres:"];

const fits = (pattern: string) => {
  const expression = new RegExp(
    `^${pattern
      .split(/\*+/)
      .map((part) => part.replace(/[\\^$.|?+()[\]{}]/g, "\\$&"))
      .join(".*")}$`,
  );
  return own.some((name) => expression.test(name));
};

/** Whether a value of DEBUG names Plotgres. */
export function namesPlotgres(value: string | undefined): boolean {
  const patterns = (value ?? "").split(/[\s,]+/).filter((pattern) => pattern !== "");
  return (
    patterns.some((pattern) => !pattern.startsWith("-") && fits(pattern)) &&
    !patterns.some((pattern) => pattern.startsWith("-") && fits(pattern.slice(1)))
  );
}
