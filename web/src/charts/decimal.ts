import type { Value } from "../results/resultSet";
import type { ChartSpec, ChartType } from "./model";

/**
 * An exact number: `digits` divided by ten to the power of `scale`. PostgreSQL has numbers
 * that JavaScript would round, and a sum of rounded numbers is wrong.
 */
interface Decimal {
  digits: bigint;
  scale: number;
}

/** Undefined for text that is not a finite number, such as NaN and Infinity. */
function parse(text: string): Decimal | undefined {
  const [, sign, whole, fraction = "", exponent = "0"] = /^([+-]?)(\d+)(?:\.(\d*))?(?:e([+-]?\d+))?$/i.exec(text) ?? [];
  if (whole === undefined) {
    return undefined;
  }
  const digits = BigInt(`${sign === "-" ? "-" : ""}${whole}${fraction}`);
  const scale = fraction.length - Number(exponent);
  return scale < 0 ? { digits: digits * 10n ** BigInt(-scale), scale: 0 } : { digits, scale };
}

function toText({ digits, scale }: Decimal): string {
  const padded = String(digits < 0n ? -digits : digits).padStart(scale + 1, "0");
  const whole = padded.slice(0, padded.length - scale);
  return `${digits < 0n ? "-" : ""}${whole}${scale > 0 ? `.${padded.slice(-scale)}` : ""}`;
}

const digitsAt = ({ digits, scale }: Decimal, target: number) => digits * 10n ** BigInt(target - scale);

function add(a: Decimal, b: Decimal): Decimal {
  const scale = Math.max(a.scale, b.scale);
  return { digits: digitsAt(a, scale) + digitsAt(b, scale), scale };
}

/** Rounded like PostgreSQL does: a half goes away from zero. */
function divide({ digits, scale }: Decimal, by: number): Decimal {
  const divisor = BigInt(by);
  const target = scale + 4;
  const twice = digits * 10n ** 4n * 2n;
  const rounded = (twice + (digits < 0n ? -divisor : divisor)) / (divisor * 2n);
  return { digits: rounded, scale: target };
}

const withoutZeros = (text: string) => (text.includes(".") ? text.replace(/\.?0+$/, "") : text);

/** The digits after the point, or undefined if it is not a finite number. */
export const decimalsOf = (text: string): number | undefined => parse(text)?.scale;

/** The same text for the same number: "1.50" and "1.5" are one. Other text stays as it is. */
export function canonical(text: string): string {
  const number = parse(text);
  return number === undefined ? text : withoutZeros(toText(number));
}

/** `a` less `b`, or undefined if one of them is not a finite number. */
export function difference(a: string, b: string): string | undefined {
  const [from, to] = [parse(a), parse(b)];
  return from && to && toText(add(from, { ...to, digits: -to.digits }));
}

/** The order of PostgreSQL, where NaN is the largest number. */
export function compareNumbers(a: string, b: string): number {
  const [left, right] = [parse(a), parse(b)];
  if (left && right) {
    const { digits } = add(left, { ...right, digits: -right.digits });
    return digits < 0n ? -1 : digits > 0n ? 1 : 0;
  }
  const rank = (text: string, number: Decimal | undefined) => (number ? 1 : text === "-Infinity" ? 0 : text === "Infinity" ? 2 : 3);
  return rank(a, left) - rank(b, right);
}

export type Combine = "none" | "sum" | "average" | "min" | "max";

/** Rows add up in a pivot table. A chart shows what it gets, so two rows for one place may be a mistake. */
export const defaultCombine = (type: ChartType): Combine => (type === "pivot" ? "sum" : "none");
export const combineOf = ({ type, combine }: Pick<ChartSpec, "type" | "combine">): Combine => combine ?? defaultCombine(type);

/** One value for several, as the aggregates of PostgreSQL do it: NULL does not count, unless there is nothing else. */
export function combineValues(values: readonly Value[], how: Combine): Value {
  const present = values.filter((value) => value !== null);
  const [first] = present;
  if (first === undefined) {
    return null;
  }
  if (how === "min" || how === "max") {
    const wanted = how === "min" ? -1 : 1;
    return present.reduce((best, value) => (Math.sign(compareNumbers(value, best)) === wanted ? value : best));
  }
  if (present.length === 1) {
    return first;
  }
  let sum: Decimal = { digits: 0n, scale: 0 };
  const special = new Set<string>();
  for (const value of present) {
    const number = parse(value);
    if (number === undefined) {
      special.add(value);
    } else {
      sum = add(sum, number);
    }
  }
  if (special.size > 0) {
    const [only = "NaN"] = special;
    return special.size === 1 ? only : "NaN"; // Infinity and -Infinity together are not a number.
  }
  return how === "average" ? withoutZeros(toText(divide(sum, present.length))) : toText(sum);
}
