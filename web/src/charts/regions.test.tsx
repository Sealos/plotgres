import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { changeType } from "../questions/changeType";
import { resultFromColumns, type Value } from "../results/resultSet";
import { Chart } from "./Chart";
import { ambiguous, languages, otherNames, readCountries } from "./countries";
import shapes from "./countries.json";
import server from "./countryNames.json";
import type { Combine } from "./decimal";
import type { MapChart } from "./mapModel";
import { prepareChart } from "./model";
import { PaperContext } from "./paper";

vi.mock("./MapCanvas", async () => {
  const { PaperMap } = await import("./PaperMap");
  return { default: PaperMap };
});

const countries = readCountries(shapes);
const resultOf = (places: readonly Value[], values: readonly Value[]) =>
  resultFromColumns(
    [
      { name: "country", type: "text" },
      { name: "orders", type: "integer" },
    ],
    [places, values],
  );

function prepare(
  places: readonly Value[],
  values: readonly Value[] = places.map((_, index) => String(index + 1)),
  combine?: Combine,
) {
  return prepareChart(
    resultOf(places, values),
    { type: "regions", x: "country", series: [{ column: "orders" }], ...(combine === undefined ? {} : { combine }) },
    undefined,
    countries,
  );
}
function ready(...given: Parameters<typeof prepare>): { chart: MapChart; notes: readonly string[] } {
  const prepared = prepare(...given);
  if (prepared.state !== "ready" || prepared.chart.type !== "map") {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  return { chart: prepared.chart, notes: prepared.notes };
}

describe("a country", () => {
  it("is found by its codes and by its names in several languages, however they are written", () => {
    for (const name of ["DE", "de", "DEU", "276", "Germany", " germany ", "Deutschland", "Allemagne", "Alemania"]) {
      expect(countries.find(name)?.name, name).toBe("Germany");
    }
    const named: Record<string, string> = {
      USA: "United States",
      UK: "United Kingdom",
      "United States of America": "United States",
      "Côte d’Ivoire": "Côte d'Ivoire",
      "Ivory Coast": "Côte d'Ivoire",
      Türkiye: "Turkey",
      "Czech Republic": "Czech Republic",
      "40": "Austria",
      "004": "Afghanistan",
      NO: "Norway",
      FR: "France",
      XK: "Kosovo",
      TW: "Taiwan",
      KOR: "Republic of Korea",
      "South Korea": "Republic of Korea",
      Niger: "Niger",
      Nigeria: "Nigeria",
      Georgia: "Georgia",
      Guinea: "Guinea",
      "Northern Cyprus": "Northern Cyprus",
      "Congo-Kinshasa": "Democratic Republic of the Congo",
      CG: "Republic of the Congo",
      Samoa: "Samoa",
      Ireland: "Ireland",
      Sudan: "Sudan",
    };
    for (const [text, name] of Object.entries(named)) {
      expect(countries.find(text)?.name, text).toBe(name);
    }
    for (const text of [
      "",
      "Atlantis",
      "ZZ",
      "999",
      "Bavaria",
      "-99",
      "constructor",
      "__proto__",
      "Kongo",
      "Congo",
      "Korea",
      "America",
      "England",
    ]) {
      expect(countries.find(text), text).toBeUndefined();
    }
  });

  it("is found on the server by the same names", async () => {
    const run = "Run node scripts/country-names.ts, because something that decides about names has changed.";
    const decisions = JSON.stringify([
      languages,
      otherNames,
      ambiguous,
      shapes.countries.map(({ name, code, code3, number }) => [name, code, code3, number]),
    ]);
    const sum = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(decisions));
    expect([...new Uint8Array(sum)].map((byte) => byte.toString(16).padStart(2, "0")).join(""), run).toBe(
      server.decided,
    );

    expect(server.names).toHaveLength(countries.all.length);
    const known = new Map(
      server.names.flatMap((names, index) => names.split("|").map((name) => [name, countries.all[index]] as const)),
    );
    for (const [name, code] of Object.entries(otherNames)) {
      expect(known.get(name)?.name, `${name}. ${run}`).toBe(countries.find(code)?.name);
    }
    for (const name of ambiguous) {
      expect(known.has(name), name).toBe(false);
    }
    // The rest comes from the browser. Another one can have other names, and never one of another country.
    const missing = [...countries.names.keys()].filter((name) => !known.has(name));
    for (const [name, country] of known) {
      expect([undefined, country], name).toContain(countries.names.get(name));
      if (!countries.names.has(name)) {
        missing.push(name);
      }
    }
    expect(missing.length, `${missing.join(", ")}. ${run}`).toBeLessThan(30);
  });

  it("has a shape, and its own English name leads to it", () => {
    for (const country of countries.all) {
      expect(country.shapes.areas.length, country.name).toBeGreaterThan(0);
      expect(countries.find(country.name), country.name).toBe(country);
      for (const [latitude, longitude] of country.shapes.areas.flat(2)) {
        expect(Math.abs(latitude) <= 90 && Math.abs(longitude) <= 180).toBe(true);
      }
    }
  });

  it("closes its lines, so that no edge crosses the map", () => {
    // Every point of a ring is near the next one, also from the last to the first. Only Antarctica has an edge along the pole.
    for (const country of countries.all.filter(({ name }) => name !== "Antarctica" && name !== "Russian Federation")) {
      for (const ring of country.shapes.areas.flat()) {
        const longest = Math.max(
          ...ring.map(([latitude, longitude], index) => {
            const [nextLatitude, nextLongitude] = ring[(index + 1) % ring.length] ?? [0, 0];
            return Math.hypot(nextLatitude - latitude, nextLongitude - longitude);
          }),
        );
        expect(longest, country.name).toBeLessThan(30); // The border of Canada along the 49th parallel is the longest one.
      }
    }
  });
});

describe("a map of regions", () => {
  it("has a colour, a name and a number for each country, and the largest number first on paper", () => {
    const { chart, notes } = ready(["FR", "Germany", "MLT"], ["10", "30", null]);
    expect(notes).toEqual([]);
    expect(chart.scale).toBe("orders");
    expect(chart.series.map(({ label }) => label)).toEqual(["10", "30", "No number"]);
    expect(chart.words).toEqual(["Germany: 30", "FR: 10", "MLT: NULL"]);
    const describe = Object.fromEntries(chart.places.map((place) => [place.row, chart.describe(place)]));
    expect(describe[0]).toEqual([
      { label: "country", value: "FR" },
      { label: "orders", value: "10" },
      { label: "Country", value: "France" },
    ]);
    expect(describe[1]).toEqual([
      { label: "country", value: "Germany" },
      { label: "orders", value: "30" },
    ]);
    // Nobody could see Malta without a point.
    expect(chart.places.find(({ row }) => row === 2)?.shapes.points).toHaveLength(1);
    // France lies in Europe, though it has land elsewhere.
    expect(
      chart.places.find(({ row }) => row === 0)?.main?.every(([, longitude]) => longitude > -10 && longitude < 15),
    ).toBe(true);
  });

  it("names what is no country, and rows without one", () => {
    expect(ready(["DE", "Atlantis", "Atlantis", null, ""]).notes).toEqual([
      '2 rows are not on the map, because no country is called "Atlantis". A country is found by its ISO code or its name.',
      "2 rows have no country.",
    ]);
    expect(ready(["DE", ...Array.from({ length: 13 }, (_, index) => `X${String(index)}`)]).notes[0]).toContain(
      '"X9" and 3 more.',
    );
    expect(prepare(["Atlantis"])).toMatchObject({
      state: "incompatible",
      reason: expect.stringContaining("Atlantis") as string,
    });
  });

  it("combines the rows of a country, however it is written, and a click has all of them", () => {
    const { chart, notes } = ready(["DE", "Germany", "FR"], ["10", "30", "5"]);
    expect(notes).toEqual(["1 country has several rows, which are combined."]);
    const germany = chart.places.find((place) => chart.describe(place)[0]?.value === "Germany");
    expect(germany === undefined ? undefined : [chart.describe(germany)[1]?.value, chart.partOf(germany).rows]).toEqual(
      ["40", [0, 1]],
    );
    expect(ready(["DE", "Germany"], ["10", "30"], "average").chart.words).toEqual(["Germany: 20"]);
    expect(prepare(["DE", "Germany"], ["10", "30"], "none")).toMatchObject({
      state: "incompatible",
      reason: expect.stringContaining("2 rows are about Germany") as string,
    });
  });

  it("waits for the countries, and then draws them with their numbers on paper", async () => {
    const result = resultOf(["DE", "FR", "Atlantis"], ["10", "30", "5"]);
    expect(prepareChart(result, { type: "regions", x: "country", series: [{ column: "orders" }] }).state).toBe(
      "loading",
    );
    render(
      <PaperContext value={{ kind: "paper", height: 300, rows: 10 }}>
        <Chart
          result={result}
          spec={{ type: "regions", x: "country", series: [{ column: "orders" }] }}
          label="Orders"
        />
      </PaperContext>,
    );
    expect(await screen.findByText("FR: 30 · DE: 10")).toBeDefined();
    expect(screen.getByText("Natural Earth")).toBeDefined();
    expect(screen.getByText(/no country is called "Atlantis"/)).toBeDefined();
  });

  it("lists all names that are not countries when somebody asks, and on paper as many as reasonable", async () => {
    const names = Array.from({ length: 75 }, (_, index) => `Nowhere ${String(index + 1)}`);
    const spec = { type: "regions", x: "country", series: [{ column: "orders" }] } as const;
    const { unmount } = render(
      <Chart result={resultOf(["DE", ...names], ["1", ...names.map(() => "1")])} spec={spec} label="Orders" />,
    );
    expect(await screen.findByText(/"Nowhere 10" and 65 more/)).toBeDefined();
    screen.getByText("Show the other 65 names that are not countries").click();
    expect(screen.getByRole("group", { name: "Names that are not countries" }).textContent).toMatch(
      /^"Nowhere 11", .*"Nowhere 75"$/,
    );
    expect(screen.getByRole("group", { name: "Names that are not countries" }).tabIndex).toBe(0);
    unmount();
    const paper = { kind: "paper", height: 300, rows: 10 } as const;
    const long = render(
      <PaperContext value={paper}>
        <Chart
          result={resultOf(
            [...names.slice(0, 10), "x".repeat(500)],
            names.slice(0, 11).map(() => "1"),
          )}
          spec={spec}
          label="Orders"
        />
      </PaperContext>,
    );
    expect(await screen.findByText(`No country either: "${"x".repeat(40)}…".`)).toBeDefined();
    long.unmount();
    // Also if there is nothing to draw.
    for (const places of [["DE", ...names], names]) {
      const drawn = render(
        <PaperContext value={paper}>
          <Chart
            result={resultOf(
              places,
              places.map(() => "1"),
            )}
            spec={spec}
            label="Orders"
          />
        </PaperContext>,
      );
      expect(
        await screen.findByText(/^No country either: "Nowhere 11", .*"Nowhere 70", and 5 more, which the table has\.$/),
      ).toBeDefined();
      drawn.unmount();
    }
  });

  it("starts with the column that has countries", () => {
    const result = resultFromColumns(
      [
        { name: "day", type: "date" },
        { name: "Country", type: "text" },
        { name: "n", type: "integer" },
      ],
      [["2026-01-01"], ["DE"], ["1"]],
    );
    expect(changeType(result, { type: "line", x: "day", series: [{ column: "n" }] }, "regions")).toMatchObject({
      type: "regions",
      x: "Country",
      series: [{ column: "n" }],
    });
  });
});
