import { isTemporal } from "../results/resultSet";
import { canonical, decimalsOf } from "./decimal";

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
  const match = /^(\d{4})-(\d\d)-(\d\d)(?: (\d\d):(\d\d):(\d\d)(\.\d+)?(?:([+-])(\d\d)(?::(\d\d))?(?::(\d\d))?)?)?$/.exec(text ?? "");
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

const dateParts: Record<Exclude<DateStyle, "iso">, Intl.DateTimeFormatOptions> = {
  auto: { year: "numeric", month: "short", day: "numeric" },
  short: { year: "numeric", month: "2-digit", day: "2-digit" },
  long: { year: "numeric", month: "long", day: "numeric" },
  month: { year: "numeric", month: "short" },
  year: { year: "numeric" },
};

const day = 86_400_000;

export type Format = ReturnType<typeof createFormat>;

/** Writes the values of a chart. `language` is a tag such as "de-CH". */
export function createFormat(spec: FormatSpec = {}, language = browserLanguage()) {
  const { numbers = "auto", decimals, prefix = "", suffix = "", dates = "auto" } = spec;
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
    const format = (known.get(key) as Intl.DateTimeFormat | undefined) ?? new Intl.DateTimeFormat(language, { ...options, timeZone: "UTC" });
    known.set(key, format);
    return format;
  };

  const withUnits = (text: string) => {
    const [sign = ""] = /^[-\u2212]/.exec(text) ?? [];
    return `${sign}${prefix}${text.slice(sign.length)}${suffix}`;
  };

  const timeOf = (clock: number): Intl.DateTimeFormatOptions => ({
    hour: "2-digit",
    minute: "2-digit",
    ...(clock % 60_000 === 0 ? {} : { second: "2-digit" }),
    ...(clock % 1000 === 0 ? {} : { fractionalSecondDigits: 3 }),
  });

  return {
    /** Of dates, "month" for example. An axis has no use for more ticks than that. */
    dates,

    /** Writes a number of PostgreSQL. All its digits stay, unless the settings ask for fewer. */
    number(text: string): string {
      const scale = decimalsOf(text);
      if (scale === undefined) {
        return text; // NaN and Infinity
      }
      let options: Intl.NumberFormatOptions;
      if (numbers === "compact") {
        options = { notation: "compact", ...(decimals === undefined ? { maximumSignificantDigits: 3 } : { minimumFractionDigits: decimals, maximumFractionDigits: decimals }) };
      } else if (numbers === "percent") {
        options = { style: "percent", minimumFractionDigits: decimals ?? 0, maximumFractionDigits: decimals ?? 2 };
      } else if (decimals === undefined && scale > 20) {
        return withUnits(canonical(text)); // More than every browser can write.
      } else {
        options = { useGrouping: numbers !== "plain", minimumFractionDigits: decimals ?? scale, maximumFractionDigits: decimals ?? scale };
      }
      // As text, it is rounded from all its digits.
      return withUnits(numberFormat({ ...options, signDisplay: "negative" }).format(text as Intl.StringNumericLiteral));
    },

    /** Writes a tick of an axis. `step` is less than the distance between two of them, so that no two look the same. */
    tick(value: number, step: number, largest: number): string {
      const needed = (unit: number) => Math.min(Math.max(Math.ceil(-Math.log10(step / unit)), 0), 20);
      if (numbers === "percent") {
        return withUnits(numberFormat({ style: "percent", maximumFractionDigits: needed(0.01) }).format(value));
      }
      const unit = 1000 ** Math.floor(Math.log10(Math.max(largest, 1)) / 3);
      const short = numbers === "compact" || (numbers === "auto" && largest >= 10_000 && needed(unit) <= 2);
      return withUnits(
        numberFormat({
          notation: short ? "compact" : "standard",
          maximumFractionDigits: short ? needed(unit) : needed(1),
          // Four digits are often years.
          useGrouping: numbers !== "plain" && largest >= 10_000,
        }).format(value),
      );
    },

    /** Writes a date or a time of PostgreSQL. `withTime` is false if the time says nothing, see areDays. */
    date(text: string, withTime: boolean): string {
      const time = parseTime(text);
      if (time === null || dates === "iso") {
        return withTime ? text : text.replace(midnight, "");
      }
      const parts = dateParts[dates];
      return dateFormat({ ...parts, ...(withTime && dates !== "month" && dates !== "year" ? timeOf(time.clock) : {}) }).format(time.clock);
    },

    /** Writes a tick of an axis with times. Empty if it would only repeat the one before. */
    timeTick(clock: number, isFirst = false): string {
      const isDay = clock % day === 0;
      const date = new Date(clock);
      const startsMonth = isDay && date.getUTCDate() === 1;
      const startsYear = startsMonth && date.getUTCMonth() === 0;
      if (!isFirst && ((dates === "month" && !startsMonth) || (dates === "year" && !startsYear))) {
        return "";
      }
      if (dates === "iso") {
        const text = date.toISOString();
        return isDay ? text.slice(0, 10) : text.slice(0, clock % 60_000 === 0 ? 16 : clock % 1000 === 0 ? 19 : 23).replace("T", " ");
      }
      if (dates !== "auto") {
        return dateFormat({ ...dateParts[dates], ...(isDay || dates === "month" || dates === "year" ? {} : timeOf(clock)) }).format(clock);
      }
      if (!isDay) {
        return dateFormat(timeOf(clock)).format(clock);
      }
      // Dates that need no neighbour to be understood.
      return dateFormat(startsYear ? { year: "numeric" } : startsMonth ? { month: "short" } : { month: "short", day: "numeric" }).format(clock);
    },
  };
}

export const nullLabel = "NULL";
const emptyLabel = "(empty)";

/**
 * The names of categories, one for each text. One without a value differs from an empty text.
 * Numbers stay as they are, because they are names here, such as years.
 */
export function categoryLabels(texts: readonly (string | null)[], type: string, format: Format): string[] {
  const temporal = isTemporal(type);
  const withTime = temporal && !areDays(texts, type);
  return texts.map((text) => {
    if (text === null) {
      return nullLabel;
    }
    if (text === "") {
      return emptyLabel;
    }
    if (temporal) {
      return format.date(text, withTime);
    }
    if (type === "boolean") {
      return text === "t" ? "true" : text === "f" ? "false" : text;
    }
    // Quoted if it could be taken for one of the labels above.
    return text === nullLabel || text === emptyLabel ? `"${text}"` : text;
  });
}
