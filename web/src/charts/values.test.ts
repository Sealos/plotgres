import { describe, expect, it } from "vitest";

import { alike, assignColors, type ColorSlot, colorsInOrder, colorSlots } from "./colors";
import { averageDigits, canonical, combineValues, compareNumbers, difference, rounded, shareOf } from "./decimal";
import { categoryLabels, createFormat, type FormatSpec } from "./format";

describe("combined values", () => {
  it("are exact, also beyond the numbers of JavaScript", () => {
    expect(combineValues(["9007199254740993", "1"], "sum")).toBe("9007199254740994");
    expect(combineValues(["0.1", "0.2"], "sum")).toBe("0.3");
    expect(combineValues(["-1.50", "0.5"], "sum")).toBe("-1.00");
    expect(combineValues(["1e+20", "1", "5e-07"], "sum")).toBe("100000000000000000001.0000005");
    expect(combineValues(["9007199254740993", "9007199254740992"], "max")).toBe("9007199254740993");
    expect(difference("9007199254740993", "9007199254740992")).toBe("1");
  });

  it("leave out NULL like PostgreSQL, unless there is nothing else", () => {
    expect(combineValues([null, "4", null, "2"], "average")).toBe("3");
    expect(combineValues([null, "4"], "sum")).toBe("4");
    expect(combineValues([null, null], "sum")).toBeNull();
  });

  it("round averages only once, when they are written", () => {
    const write = (values: string[], spec: FormatSpec = {}) =>
      createFormat(spec, "en", averageDigits).number(combineValues(values, "average") ?? "");
    expect(write(["1", "1", "2"])).toBe("1.3333");
    expect(write(["-1", "-1", "-3"])).toBe("-1.6667");
    expect(write(["1", "2"])).toBe("1.5");
    // 0.004975 is 0.0050 with four digits, and that would be 0.01.
    const low = ["1", ...Array.from({ length: 200 }, () => "0")];
    expect(write(low, { decimals: 2 })).toBe("0.00");
    expect(write(low, { decimals: 10 })).toBe("0.0049751244");
    expect(write(low, { numbers: "percent", decimals: 4 })).toBe("0.4975%");
    // Exactly a half goes away from zero.
    expect(write(["0.01", "0"], { decimals: 2 })).toBe("0.01");
    expect(createFormat({}, "en", 25).number("0.123456789012345678901234567890")).toBe("0.1234567890123456789012346");
  });

  it("know NaN and Infinity", () => {
    expect(combineValues(["1", "NaN"], "sum")).toBe("NaN");
    expect(combineValues(["1", "Infinity"], "average")).toBe("Infinity");
    expect(combineValues(["-Infinity", "Infinity"], "sum")).toBe("NaN");
    expect(combineValues(["1", "NaN", "Infinity"], "max")).toBe("NaN");
    expect(combineValues(["1", "-Infinity"], "min")).toBe("-Infinity");
  });

  it("compare by value, not by text", () => {
    expect(canonical("1.50")).toBe(canonical("1.5"));
    expect(canonical("100")).toBe("100");
    expect([canonical("0.0"), canonical("-10.00"), canonical("10.010")]).toEqual(["0", "-10", "10.01"]);
    // Trying each zero again would take a minute here.
    const long = `1${"0".repeat(400_000)}1.5`;
    expect(canonical(`${long}0`) === long).toBe(true);
    expect(["10", "9", "-1", "NaN"].sort(compareNumbers)).toEqual(["-1", "9", "10", "NaN"]);
  });
});

describe("numbers", () => {
  const write = (text: string, spec?: FormatSpec, language = "en") => createFormat(spec, language).number(text);

  it("keep every digit, and follow the language", () => {
    expect(write("12345678901234567890.10")).toBe("12,345,678,901,234,567,890.10");
    expect(write("1234567.5", {}, "de")).toBe("1.234.567,5");
    expect(write("2026")).toBe("2,026");
    expect(write("NaN", { prefix: "€" })).toBe("NaN");
    expect(write(`0.${"1".repeat(30)}`)).toBe(`0.${"1".repeat(30)}`);
  });

  it("are never infinite or zero because they are too large or too small for JavaScript", () => {
    const large = combineValues(["1e308", "1e308"], "sum") ?? "";
    const digits = `2${"0".repeat(308)}`;
    expect(write(large)).toBe(`200${",000".repeat(102)}`);
    expect(write(`${large}.5`, {}, "de")).toBe(`200${".000".repeat(102)},5`);
    expect(write(large, { numbers: "plain" })).toBe(digits);
    expect(write(large, { numbers: "compact", prefix: "€" })).toBe(`€${digits}`);
    expect(write(`-${large}.55`, { decimals: 1 })).toBe(`-200${",000".repeat(102)}.6`);
    expect(write(large, { numbers: "percent" })).toBe(`${digits}00%`);
    expect(write("1e-400", { numbers: "compact" })).toBe(`0.${"0".repeat(399)}1`);
    expect(write("0e-400", { numbers: "compact" })).toBe("0");
  });

  it("are rounded and divided exactly", () => {
    expect([
      rounded("-0.05", 1),
      rounded("0.04", 1),
      rounded("7", 2),
      rounded("0.5", 0, 2),
      rounded("0.12345", 1, 2),
    ]).toEqual(["-0.1", "0.0", "7.00", "50", "12.3"]);
    expect(Number(shareOf("1e308", "-2e308"))).toBe(0.5);
    expect(shareOf("1", "0")).toBeUndefined();
  });

  it("follow the settings", () => {
    expect(write("1234567.5", { numbers: "plain" })).toBe("1234567.5");
    expect(write("1234567", { numbers: "compact" })).toBe("1.23M");
    expect(write("0.12345", { numbers: "percent" })).toBe("12.35%");
    expect(write("-1234.567", { decimals: 1, prefix: "€", suffix: " net" })).toBe("-€1,234.6 net");
    // Rounded from the text: as a number this would be ...992.
    expect(write("9007199254740993", { decimals: 0 })).toBe("9,007,199,254,740,993");
    expect(write("-0.001", { decimals: 1 })).toBe("0.0");
  });
});

describe("dates", () => {
  const write = (text: string, dates?: FormatSpec["dates"], language = "en-GB", withTime = false) =>
    createFormat(dates === undefined ? {} : { dates }, language).date(text, withTime);

  it("follow the language, and never move to another day", () => {
    expect(write("2026-01-31")).toBe("31 Jan 2026");
    expect(write("2026-01-31", "long", "it")).toBe("31 gennaio 2026");
    expect(write("2026-01-31", "short", "en-US")).toBe("01/31/2026");
    expect(write("2026-01-31 00:00:00-11", "month")).toBe("Jan 2026");
    expect(write("2026-01-31 23:30:00+02", "auto", "en-GB", true)).toBe("31 Jan 2026, 23:30");
    expect(write("2026-01-31 23:30:05.25+02", "auto", "en-GB", true)).toBe("31 Jan 2026, 23:30:05.250");
  });

  it("stay as they are if nothing else can write them", () => {
    expect(write("infinity", "long")).toBe("infinity");
    expect(write("0044-03-15 BC", "long")).toBe("0044-03-15 BC");
    expect(write("2026-01-31 23:30:00.123456+02", "iso", "en-GB", true)).toBe("2026-01-31 23:30:00.123456+02");
  });

  it("never have the same name for two different values", () => {
    const names = (texts: (string | null)[], dates: FormatSpec["dates"] = "auto", type = "timestamp with time zone") =>
      categoryLabels(texts, type, createFormat({ dates }, "en-GB"));
    // Clocks show this hour twice.
    expect(names(["2026-10-25 02:30:00+02", "2026-10-25 02:30:00+01", null, "2026-10-25 03:30:00+01"])).toEqual([
      "25 Oct 2026, 02:30 (+02)",
      "25 Oct 2026, 02:30 (+01)",
      "NULL",
      "25 Oct 2026, 03:30",
    ]);
    expect(
      names(["2026-01-01 10:00:00.0001", "2026-01-01 10:00:00.0002"], "auto", "timestamp without time zone"),
    ).toEqual(["2026-01-01 10:00:00.0001", "2026-01-01 10:00:00.0002"]);
    expect(names(["2026-01-01", "2026-01-02"], "month", "date")).toEqual(["1 Jan 2026", "2 Jan 2026"]);
    expect(names(["2026-01-01", "2026-02-01"], "year", "date")).toEqual(["1 Jan 2026", "1 Feb 2026"]);
    expect(names(["2026-01-01", "2026-02-01", "2026-01-01"], "month", "date")).toEqual([
      "Jan 2026",
      "Feb 2026",
      "Jan 2026",
    ]);
  });

  it("tell texts apart that look like NULL, or like one that is quoted", () => {
    expect(categoryLabels([null, "NULL", '"NULL"', "", "(empty)", "null"], "text", createFormat({}, "en"))).toEqual([
      "NULL",
      '"NULL"',
      '""NULL""',
      "(empty)",
      '"(empty)"',
      "null",
    ]);
  });

  it("are right before 1970, also just before midnight", () => {
    expect(write("1969-12-31 23:59:59.9999", "auto", "en-GB", true)).toBe("31 Dec 1969, 23:59:59.999");
    expect(write("1969-12-31 23:59:59.289", "auto", "en-GB", true)).toBe("31 Dec 1969, 23:59:59.289");
  });

  it("have ticks that say what is new", () => {
    const format = createFormat({}, "en-GB");
    expect(
      [Date.UTC(2026, 0, 1), Date.UTC(2026, 1, 1), Date.UTC(2026, 1, 3), Date.UTC(2026, 1, 3, 9, 30)].map((clock) =>
        format.timeTick(clock),
      ),
    ).toEqual(["2026", "Feb", "3 Feb", "09:30"]);
    const years = createFormat({ dates: "year" }, "en-GB");
    expect([
      years.timeTick(Date.UTC(2026, 2, 1), true),
      years.timeTick(Date.UTC(2026, 6, 1)),
      years.timeTick(Date.UTC(2027, 0, 1)),
    ]).toEqual(["2026", "", "2027"]);
  });
});

describe("the colours of names", () => {
  const channels = ["Online", "Partners", "Phone", "Store"];

  it("do not depend on the order", () => {
    const colorsOf = (names: string[]) => new Map(assignColors(names).map((slot, index) => [names[index], slot]));
    expect(colorsOf([...channels].reverse())).toEqual(colorsOf(channels));
  });

  it("stay when others leave or come", () => {
    const known = new Map<string, ColorSlot>();
    const before = assignColors(channels, known);
    expect(assignColors(["Store"], known)).toEqual([before[3]]);
    expect(assignColors(["Fax", ...channels], known).slice(1)).toEqual(before);
  });

  it("can be told apart with every colour vision: all of four, and neighbours of more", () => {
    const lookAlike = (a?: ColorSlot, b?: ColorSlot) =>
      alike.some((pair) => a !== undefined && b !== undefined && a !== b && pair.includes(a) && pair.includes(b));
    for (let round = 0; round < 300; round++) {
      const slots = assignColors(
        Array.from({ length: (round % 8) + 1 }, (_, index) => `name ${String(round * 7 + index)}`),
      );
      expect(new Set(slots).size).toBe(slots.length);
      for (const [index, slot] of slots.entries()) {
        const others = slots.length <= 4 ? slots.slice(index + 1) : [slots[index + 1]];
        expect(
          others.some((other) => lookAlike(slot, other)),
          slots.join(" "),
        ).toBe(false);
      }
    }
  });

  it("use the whole palette", () => {
    const used = new Set(Array.from({ length: 200 }, (_, index) => assignColors([`name ${String(index)}`])[0]));
    expect(used.size).toBe(colorSlots.length);
  });
});

it("gives columns the colours of the palette in order, and leaves out those that were chosen", () => {
  expect(colorsInOrder([undefined, undefined, undefined])).toEqual([1, 2, 3]);
  expect(colorsInOrder([undefined, 1, undefined, 1])).toEqual([2, 1, 3, 1]);
});
