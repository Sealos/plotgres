import { isTemporal, type Period } from "../results/resultSet";
import { canonical, decimalsOf, rounded } from "./decimal";

export type NumberStyle = "auto" | "plain" | "compact" | "percent";
export type DateStyle = "auto" | "iso" | "short" | "long" | "month" | "year";

/** How values are written. Everything that is left out follows the language of the browser. */
export interface FormatSpec {
  numbers?: NumberStyle;
  /** Digits after the point. Without it there are as many as the value has. */
  decimals?: number;
  /** Before and after each number, such as "€" and " kg". */
  prefix?: string;
  suffix?: string;
  dates?: DateStyle;
  /** Groups digits only in numbers with five or more before the point. */
  fromFiveDigits?: boolean;
}

export interface PointInTime {
  /** Milliseconds, as if the clock time of the text were in UTC. */
  clock: number;
  /** Milliseconds. Differs from `clock` by the offset in the text. */
  instant: number;
}

/**
 * Milliseconds for "2026-01-31" or "2026-01-31 09:30:00.5+02". The axis
 * shows the clock time, the same as the text, whatever the time zone of the browser.
 * The instant is only for the order, see withoutGoingBack. Years before 1 or after 9999 are not placed.
 */
export function parseTime(text: string | null): PointInTime | null {
  const match =
    /^(\d{4})-(\d\d)-(\d\d)(?: (\d\d):(\d\d):(\d\d)(\.\d+)?(?:([+-])(\d\d)(?::(\d\d))?(?::(\d\d))?)?)?$/.exec(
      text ?? "",
    );
  if (match === null) {
    return null;
  }
  const [, year, month, day, hour = "00", minute = "00", second = "00", fraction = "", sign = "+", ...offset] = match;
  const time = Date.parse(`${year ?? ""}-${month ?? ""}-${day ?? ""}T${hour}:${minute}:${second}Z`);
  if (Number.isNaN(time)) {
    return null;
  }
  const clock = time + Number(`0${fraction}`) * 1000;
  const [hours = 0, minutes = 0, seconds = 0] = offset.map((part: string | undefined) => Number(part ?? 0));
  const ahead = (hours * 3600 + minutes * 60 + seconds) * 1000;
  return { clock, instant: sign === "-" ? clock + ahead : clock - ahead };
}

const midnight = / 00:00:00([+-][\d:]+)?$/;

/** Whether the time of these values says nothing, as in what date_trunc makes. */
export const areDays = (texts: readonly (string | null)[], type: string) =>
  type === "date" || (type.startsWith("timestamp") && texts.every((text) => text === null || midnight.test(text)));

/** The language of the browser, not that of its operating system. */
export const browserLanguage = () => (navigator.language === "" ? "en" : navigator.language);

/** Quarters are only written where the builder made them. Nobody can choose them. */
type WrittenStyle = DateStyle | "quarter";

const dateParts: Record<Exclude<WrittenStyle, "iso" | "quarter">, Intl.DateTimeFormatOptions> = {
  auto: { year: "numeric", month: "short", day: "numeric" },
  short: { year: "numeric", month: "2-digit", day: "2-digit" },
  long: { year: "numeric", month: "long", day: "numeric" },
  month: { year: "numeric", month: "short" },
  year: { year: "numeric" },
};

const day = 86_400_000;

const quarterOf = (clock: number) => {
  const date = new Date(clock);
  return `Q${String(Math.floor(date.getUTCMonth() / 3) + 1)} ${String(date.getUTCFullYear())}`;
};

export interface Format {
  forPeriod: (period: Period | undefined) => Format;
  readonly dates: WrittenStyle;
  number: (text: string) => string;
  tick: (value: number, step: number, largest: number) => string;
  notZero: (text: string) => string;
  date: (text: string, withTime: boolean, style?: WrittenStyle) => string;
  timeTick: (clock: number, isFirst?: boolean) => string;
}

/**
 * Writes the values of a chart. `language` is a tag such as "de-CH". `mostDigits` after the point
 * are written if the settings do not say how many. Only averages have more, see combineValues.
 */
export function createFormat(
  spec: Omit<FormatSpec, "dates"> & { dates?: WrittenStyle } = {},
  language = browserLanguage(),
  mostDigits = Infinity,
): Format {
  const { numbers = "auto", decimals, prefix = "", suffix = "", dates = "auto", fromFiveDigits = false } = spec;
  const useGrouping = numbers !== "plain" && (fromFiveDigits ? "min2" : "always");
  const known = new Map<string, Intl.NumberFormat | Intl.DateTimeFormat>();
  // Making one is slow, and a table has many cells.
  const numberFormat = (options: Intl.NumberFormatOptions) => {
    const key = JSON.stringify(options);
    const format = (known.get(key) as Intl.NumberFormat | undefined) ?? new Intl.NumberFormat(language, options);
    known.set(key, format);
    return format;
  };
  const dateFormat = (options: Intl.DateTimeFormatOptions) => {
    const key = `date ${JSON.stringify(options)}`;
    // Positions are clock times, see parseTime.
    const format =
      (known.get(key) as Intl.DateTimeFormat | undefined) ??
      new Intl.DateTimeFormat(language, { ...options, timeZone: "UTC" });
    known.set(key, format);
    return format;
  };

  const withUnits = (text: string) => {
    const [sign = ""] = /^[-\u2212]/.exec(text) ?? [];
    return `${sign}${prefix}${text.slice(sign.length)}${suffix}`;
  };

  /** Whether JavaScript takes it for infinity, or for zero although it is not. */
  const isBeyondNumbers = (text: string) => {
    const number = Number(text);
    return !Number.isFinite(number) || (number === 0 && /^[^e]*[1-9]/i.test(text));
  };
  /** For what Intl cannot write: all digits, or as many as the settings say. */
  const exactly = (text: string, digits: number) => {
    const isPercent = numbers === "percent";
    const exact = rounded(text, decimals ?? (isPercent ? 2 : digits), isPercent ? 2 : 0);
    const [, sign = "", whole = "", fraction] =
      /^(-?)(\d+)(?:\.(\d+))?$/.exec(decimals === undefined ? canonical(exact) : exact) ?? [];
    // The same marks as in the numbers that Intl writes, which can be beside it.
    const written = numberFormat({ useGrouping: numbers === "auto" && useGrouping }).format(BigInt(whole));
    const point =
      numberFormat({})
        .formatToParts(0.5)
        .find(({ type }) => type === "decimal")?.value ?? ".";
    return withUnits(
      `${sign}${written}${fraction === undefined ? "" : `${point}${fraction.replace(/\d/g, (digit) => numberFormat({}).format(Number(digit)))}`}${isPercent ? "%" : ""}`,
    );
  };

  const timeOf = (clock: number): Intl.DateTimeFormatOptions => ({
    hour: "2-digit",
    minute: "2-digit",
    ...(clock % 60_000 === 0 ? {} : { second: "2-digit" }),
    ...(clock % 1000 === 0 ? {} : { fractionalSecondDigits: 3 }),
  });

  return {
    /** The same for dates that were cut to a period, unless a person chose how dates are written. */
    forPeriod(period: Period | undefined) {
      return dates === "auto" && (period === "month" || period === "quarter" || period === "year")
        ? createFormat({ ...spec, dates: period }, language, mostDigits)
        : this;
    },

    /** Of dates, "month" for example. An axis has no use for more ticks than that. */
    dates,

    /** Writes a number of PostgreSQL. All its digits stay, unless the settings ask for fewer. */
    number(text: string): string {
      const scale = decimalsOf(text);
      if (scale === undefined) {
        return text; // NaN and Infinity
      }
      const digits = Math.min(scale, mostDigits);
      if (isBeyondNumbers(text)) {
        return exactly(text, digits);
      }
      let options: Intl.NumberFormatOptions;
      if (numbers === "compact") {
        options = {
          notation: "compact",
          ...(decimals === undefined
            ? { maximumSignificantDigits: 3 }
            : { minimumFractionDigits: decimals, maximumFractionDigits: decimals }),
        };
      } else if (numbers === "percent") {
        options = { style: "percent", minimumFractionDigits: decimals ?? 0, maximumFractionDigits: decimals ?? 2 };
      } else if (decimals === undefined && digits > 20) {
        return exactly(text, digits); // More than every browser can write.
      } else {
        options = {
          useGrouping,
          minimumFractionDigits: decimals ?? (scale > digits ? 0 : digits),
          maximumFractionDigits: decimals ?? digits,
        };
      }
      // As text, it is rounded from all its digits.
      return withUnits(numberFormat({ ...options, signDisplay: "negative" }).format(text as Intl.StringNumericLiteral));
    },

    /**
     * Writes a tick of an axis with all the digits that it has. So it is never written as another
     * number, and no two look the same, whatever the units of the language are. `step`, which is less
     * than the distance between two ticks, and `largest` only decide whether a short form is easier to read.
     */
    tick(value: number, step: number, largest: number): string {
      // Without what calculating with fractions adds. Zero has no sign.
      const short = Number(value.toPrecision(15));
      // Very close ticks of large numbers only differ in the digits after those.
      const exact = (Math.abs(short - value) * 1000 < step ? short : value) + 0;
      // Four digits are often years.
      const options = { maximumSignificantDigits: 17, useGrouping: numbers !== "plain" && largest >= 10_000 };
      if (numbers === "percent") {
        return withUnits(numberFormat({ ...options, style: "percent" }).format(exact));
      }
      const unit = 1000 ** Math.floor(Math.log10(Math.max(largest, 1)) / 3);
      if (numbers === "compact" || (numbers === "auto" && largest >= 10_000 && step >= unit / 100)) {
        const parts = numberFormat({ ...options, notation: "compact" }).formatToParts(exact);
        // An end of the axis can have any number of digits. With many, the short form is not shorter.
        if ((parts.find(({ type }) => type === "fraction")?.value.length ?? 0) <= 4) {
          return withUnits(parts.map(({ value: part }) => part).join(""));
        }
      }
      return withUnits(numberFormat(options).format(exact));
    },

    /** Writes a number that is not zero, and never as one: with more digits than the settings say, if it is that small. */
    notZero(text: string): string {
      const written = this.number(text);
      if (written !== this.number("0")) {
        return written;
      }
      return withUnits(
        numberFormat({
          style: numbers === "percent" ? "percent" : "decimal",
          maximumSignificantDigits: 2,
          signDisplay: "negative",
        }).format(text as Intl.StringNumericLiteral),
      );
    },

    /** Writes a date or a time of PostgreSQL. `withTime` is false if the time says nothing, see areDays. */
    date(text: string, withTime: boolean, style: WrittenStyle = dates): string {
      const time = parseTime(text);
      if (time === null || style === "iso") {
        return withTime ? text : text.replace(midnight, "");
      }
      if (style === "quarter") {
        return quarterOf(time.clock);
      }
      const parts = dateParts[style];
      return dateFormat({
        ...parts,
        ...(withTime && style !== "month" && style !== "year" ? timeOf(time.clock) : {}),
      }).format(Math.floor(time.clock + 1e-4));
    },

    /** Writes a tick of an axis with times. Empty if it would only repeat the one before. */
    timeTick(clock: number, isFirst = false): string {
      const isDay = clock % day === 0;
      const date = new Date(clock);
      const startsMonth = isDay && date.getUTCDate() === 1;
      const startsYear = startsMonth && date.getUTCMonth() === 0;
      if (dates === "quarter") {
        return isFirst || (startsMonth && date.getUTCMonth() % 3 === 0) ? quarterOf(clock) : "";
      }
      if (!isFirst && ((dates === "month" && !startsMonth) || (dates === "year" && !startsYear))) {
        return "";
      }
      if (dates === "iso") {
        const text = date.toISOString();
        return isDay
          ? text.slice(0, 10)
          : text.slice(0, clock % 60_000 === 0 ? 16 : clock % 1000 === 0 ? 19 : 23).replace("T", " ");
      }
      if (dates !== "auto") {
        return dateFormat({
          ...dateParts[dates],
          ...(isDay || dates === "month" || dates === "year" ? {} : timeOf(clock)),
        }).format(clock);
      }
      if (!isDay) {
        return dateFormat(timeOf(clock)).format(clock);
      }
      // Dates that need no neighbour to be understood.
      return dateFormat(
        startsYear ? { year: "numeric" } : startsMonth ? { month: "short" } : { month: "short", day: "numeric" },
      ).format(clock);
    },
  };
}

export const nullLabel = "NULL";
const emptyLabel = "(empty)";

/** Whether different dates would have the same name, because only their month or their year is written. */
function areDatesTooShort(texts: readonly (string | null)[], type: string, { dates }: Format): boolean {
  if (!isTemporal(type) || (dates !== "month" && dates !== "year")) {
    return false;
  }
  const known = new Map<string, string>();
  return texts.some((text) => {
    const start = text?.slice(0, dates === "month" ? 7 : 4);
    if (text === null || start === undefined) {
      return false;
    }
    const first = known.get(start) ?? text;
    known.set(start, first);
    return first !== text;
  });
}

/** Says that the settings of dates were not followed, because different dates would look the same. */
export function shortDateNotes(texts: readonly (string | null)[], type: string, format: Format): string[] {
  return areDatesTooShort(texts, type, format)
    ? [`Several dates are in the same ${format.dates}, so they are written in full.`]
    : [];
}

/** Names for dates and times, never the same for two different ones. */
function dateLabels(texts: readonly string[], type: string, format: Format): string[] {
  const withTime = !areDays(texts, type);
  const style = areDatesTooShort(texts, type, format) ? "auto" : format.dates;
  let labels = texts.map((text) => format.date(text, withTime, style));
  // A clock shows one hour twice when daylight saving time ends. Then the offset tells them apart.
  // Times that differ by less than a millisecond need all of their text.
  for (const longer of [
    (text: string, label: string) => `${label} (${/[+-][\d:]+$/.exec(text)?.[0] ?? ""})`,
    (text: string) => text,
  ]) {
    const first = new Map<string, string>();
    const shared = new Set<string>();
    for (const [index, label] of labels.entries()) {
      const text = texts[index] ?? "";
      if ((first.get(label) ?? text) !== text) {
        shared.add(label);
      }
      first.set(label, first.get(label) ?? text);
    }
    if (shared.size === 0) {
      break;
    }
    labels = labels.map((label, index) => (shared.has(label) ? longer(texts[index] ?? "", label) : label));
  }
  return labels;
}

/**
 * The names of categories, one for each text. One without a value differs from an empty text.
 * Numbers stay as they are, because they are names here, such as years.
 */
export function categoryLabels(texts: readonly (string | null)[], type: string, format: Format): string[] {
  const dates = isTemporal(type)
    ? dateLabels(
        texts.filter((text) => text !== null),
        type,
        format,
      ).values()
    : undefined;
  return texts.map((text) => {
    if (text === null) {
      return nullLabel;
    }
    if (text === "") {
      return emptyLabel;
    }
    if (dates !== undefined) {
      return dates.next().value ?? text;
    }
    if (type === "boolean") {
      return text === "t" ? "true" : text === "f" ? "false" : text;
    }
    // Quoted if it could be taken for one of the labels above, or for a quoted one.
    return /^"*(NULL|\(empty\))"*$/.test(text) ? `"${text}"` : text;
  });
}
