import type { Value } from "../results/resultSet";
import { type ChartType, kindOf } from "./kinds";
import type { ChartSpec } from "./model";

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

/**
 * With `more` digits than the longer one of both. What follows is cut off and not rounded:
 * a number that is rounded twice can end up wrong, but one that was cut never does.
 */
function divide(a: Decimal, b: Decimal, more: number): Decimal {
  const scale = Math.max(a.scale, b.scale);
  return { digits: (digitsAt(a, scale) * 10n ** BigInt(scale + more)) / digitsAt(b, scale), scale: scale + more };
}

/** More digits than anything that is written has, see averageDigits. */
const quotientDigits = 30;
/** An average has this many digits after the point more than its values, unless the settings say otherwise. */
export const averageDigits = 4;

/** Not with a regular expression: that tries each zero of a long number again, which takes minutes. */
function withoutZeros(text: string): string {
  if (!text.includes(".")) {
    return text;
  }
  let end = text.length;
  while (text[end - 1] === "0") {
    end--;
  }
  return text.slice(0, text[end - 1] === "." ? end - 1 : end);
}

/** The digits after the point, or undefined if it is not a finite number. */
export const decimalsOf = (text: string): number | undefined => parse(text)?.scale;

/** Rounded like PostgreSQL does: a half goes away from zero. `shift` moves the point to the right before. */
export function rounded(text: string, decimals: number, shift = 0): string {
  const number = parse(text);
  if (number === undefined) {
    return text;
  }
  // Never less than no digits after the point.
  const { digits, scale } =
    shift > number.scale ? { digits: digitsAt(number, shift), scale: 0 } : { ...number, scale: number.scale - shift };
  if (scale <= decimals) {
    return toText({ digits: digitsAt({ digits, scale }, decimals), scale: decimals });
  }
  const divisor = 10n ** BigInt(scale - decimals);
  return toText({ digits: (digits * 2n + (digits < 0n ? -divisor : divisor)) / (divisor * 2n), scale: decimals });
}

/** `part` divided by the size of `whole`, or undefined if that is no number. */
export function shareOf(part: string, whole: string): string | undefined {
  const [a, b] = [parse(part), parse(whole)];
  return a && b && b.digits !== 0n
    ? toText(divide(a, { ...b, digits: b.digits < 0n ? -b.digits : b.digits }, quotientDigits))
    : undefined;
}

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
/** The first number, and as many times the way from it to the second one. Exact, and undefined if one is no number. */
export function stepsFrom(start: string, next: string, count: number): string | undefined {
  const [a, b] = [parse(start), parse(next)];
  if (a === undefined || b === undefined) {
    return undefined;
  }
  const scale = Math.max(a.scale, b.scale);
  const [from, to] = [digitsAt(a, scale), digitsAt(b, scale)];
  return withoutZeros(toText({ digits: from + (to - from) * BigInt(count), scale }));
}

export function compareNumbers(a: string, b: string): number {
  const [left, right] = [parse(a), parse(b)];
  if (left && right) {
    const { digits } = add(left, { ...right, digits: -right.digits });
    return digits < 0n ? -1 : digits > 0n ? 1 : 0;
  }
  const rank = (text: string, number: Decimal | undefined) =>
    number ? 1 : text === "-Infinity" ? 0 : text === "Infinity" ? 2 : 3;
  return rank(a, left) - rank(b, right);
}

export type Combine = "none" | "sum" | "average" | "min" | "max";

/** Rows add up in a pivot table. A chart shows what it gets, so two rows for one place may be a mistake. */
export const defaultCombine = (type: ChartType): Combine => (kindOf(type).combines === "always" ? "sum" : "none");
export const combineOf = ({ type, combine }: Pick<ChartSpec, "type" | "combine">): Combine =>
  combine ?? defaultCombine(type);

/**
 * One value for several, as the aggregates of PostgreSQL do it: NULL does not count, unless there is nothing else.
 * An average can have very many digits, which are rounded when it is written.
 */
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
  return how === "average"
    ? withoutZeros(toText(divide(sum, { digits: BigInt(present.length), scale: 0 }, quotientDigits)))
    : toText(sum);
}
