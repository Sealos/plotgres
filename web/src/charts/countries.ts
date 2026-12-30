import type { ResultSet } from "../results/resultSet";
import shapes from "./countries.json";
import { decodePolyline, type Position, type Shapes } from "./geometry";
import type { Outlines } from "./mapParts";
import { prepareRegions, type RegionColumns } from "./regionModel";

/** A country of Natural Earth, or a place that it draws on its own. */
export interface Country {
  /** In English, as Natural Earth writes it. */
  name: string;
  shapes: Shapes;
  /** Its largest parts, for a map that shows it: France without its islands in other oceans. */
  main: readonly Position[];
  /** Its larger side, in degrees. */
  size: number;
}

export interface Countries {
  all: readonly Country[];
  /** By code or name. Undefined if no country is called so. */
  find: (text: string) => Country | undefined;
  /** Every name, as `find` compares it. Codes are no names. */
  names: ReadonlyMap<string, Country>;
  /** What is below the countries that have a value: all of them. */
  outlines: Outlines;
  /** Makes a map of rows. It is loaded together with the countries, so that other charts do not have it. */
  prepare: (result: ResultSet, columns: RegionColumns) => ReturnType<typeof prepareRegions>;
}

/** In which the names of countries are known: those that the browser has in every language are the same for everybody. */
export const languages = ["en", "de", "fr", "es", "it", "pt", "nl", "pl", "sv", "da", "nb", "fi", "cs", "tr"];

/** What people write besides the names of Natural Earth and of the browser. */
export const otherNames: Record<string, string> = {
  usa: "US",
  "u.s.": "US",
  "u.s.a.": "US",
  "united states of america": "US",
  uk: "GB",
  "u.k.": "GB",
  "great britain": "GB",
  britain: "GB",
  uae: "AE",
  holland: "NL",
  "the netherlands": "NL",
  czechia: "CZ",
  "czech republic": "CZ",
  turkey: "TR",
  turkiye: "TR",
  russia: "RU",
  "south korea": "KR",
  "korea, republic of": "KR",
  "north korea": "KP",
  "korea, democratic people's republic of": "KP",
  "ivory coast": "CI",
  "cape verde": "CV",
  swaziland: "SZ",
  burma: "MM",
  "east timor": "TL",
  macedonia: "MK",
  "viet nam": "VN",
  laos: "LA",
  "iran, islamic republic of": "IR",
  "syrian arab republic": "SY",
  "tanzania, united republic of": "TZ",
  "moldova, republic of": "MD",
  "bolivia, plurinational state of": "BO",
  "venezuela, bolivarian republic of": "VE",
  "congo, the democratic republic of the": "CD",
  "democratic republic of the congo": "CD",
  "dr congo": "CD",
  drc: "CD",
  "republic of the congo": "CG",
  "brunei darussalam": "BN",
  "russian federation": "RU",
  "vatican city": "VA",
  "holy see": "VA",
  "the gambia": "GM",
  "the bahamas": "BS",
  "republic of ireland": "IE",
  micronesia: "FM",
};

/** Two countries are called so in short. A wrong one would be worse than none, so these are named below the map. */
export const ambiguous = ["congo", "kongo", "korea", "corea", "coree"];

/** Without what people write in different ways: capitals, accents, spaces and hyphens. */
const plain = (text: string) =>
  text
    .normalize("NFD")
    .replace(/\p{M}+/gu, "")
    .toLowerCase()
    .replace(/ı/g, "i")
    .replace(/[’`]/g, "'")
    .replace(/[\s_-]+/g, " ")
    .trim();

function namesOf(code: string): string[] {
  return languages.flatMap((language) => {
    const name = new Intl.DisplayNames([language], { type: "region", fallback: "none" }).of(code);
    return name === undefined ? [] : [name];
  });
}

/** The box around the parts of a country that are not much smaller than its largest one. */
function mainOf(areas: Shapes["areas"]): { main: readonly Position[]; size: number } {
  const boxes = areas.map(([outline = []]) => {
    const [latitudes, longitudes] = [outline.map(([latitude]) => latitude), outline.map(([, longitude]) => longitude)];
    const [south, north, west, east] = [
      Math.min(...latitudes),
      Math.max(...latitudes),
      Math.min(...longitudes),
      Math.max(...longitudes),
    ];
    return {
      south,
      north,
      west,
      east,
      extent: (north - south) * (east - west),
      size: Math.max(north - south, east - west),
    };
  });
  const largest = Math.max(...boxes.map(({ extent }) => extent));
  const main = boxes.filter(({ extent }) => extent >= largest / 6);
  return {
    main: main.flatMap(
      ({ south, north, west, east }) =>
        [
          [south, west],
          [north, east],
        ] as Position[],
    ),
    size: Math.max(...boxes.map(({ size }) => size)),
  };
}

export function readCountries({
  lines,
  countries,
}: {
  lines: readonly string[];
  countries: readonly {
    name: string;
    code: string;
    code3: string;
    number: string;
    areas: readonly (readonly (readonly number[])[])[];
  }[];
}): Countries {
  const decoded = lines.map((line) => decodePolyline(line, 2) ?? []);
  /** The lines of a ring, one after the other. A number below zero is a line that is drawn from its end. */
  const ringOf = (numbers: readonly number[]) =>
    numbers.flatMap((number) => {
      const line = decoded[number < 0 ? ~number : number] ?? [];
      return (number < 0 ? [...line].reverse() : line).slice(0, -1);
    });
  const all = countries.map(({ name, areas }): Country => {
    const shapes: Shapes = { points: [], lines: [], areas: areas.map((area) => area.map(ringOf)) };
    return { name, shapes, ...mainOf(shapes.areas) };
  });
  const [codes, names] = [new Map<string, Country>(), new Map<string, Country>()];
  countries.forEach(({ code, code3, number }, index) => {
    for (const each of [code, code3, number]) {
      const country = all[index];
      if (each !== "" && country !== undefined) {
        codes.set(each.toLowerCase(), country);
      }
    }
  });
  const add = (name: string, country: Country | undefined) => {
    if (country !== undefined && !names.has(plain(name))) {
      names.set(plain(name), country);
    }
  };
  all.forEach((country) => {
    add(country.name, country);
  });
  for (const [name, code] of Object.entries(otherNames)) {
    add(name, codes.get(code.toLowerCase()));
  }
  // English names count most. A name that is one country in one of the others and another country in the next, as Kongo is, is
  // none: a wrong country would be worse.
  const others = new Map<string, Country | undefined>();
  const translated = countries.map(({ code }, index) => ({
    country: all[index],
    found: code === "" ? [] : namesOf(code),
  }));
  for (const at of languages.keys()) {
    for (const { country, found } of translated) {
      const name = plain(found[at] ?? "");
      if (at === 0) {
        add(name, country);
      } else {
        others.set(name, others.has(name) && others.get(name) !== country ? undefined : country);
      }
    }
  }
  others.forEach((country, name) => {
    add(name, country);
  });
  ["", ...ambiguous].forEach((name) => {
    names.delete(name);
  });
  const known: Countries = {
    all,
    names,
    find: (text) => {
      const name = plain(text);
      // A number loses its zeros in a column with numbers: 40 is Austria.
      return codes.get(/^\d{1,3}$/.test(name) ? name.padStart(3, "0") : name) ?? names.get(name);
    },
    outlines: { land: all.flatMap(({ shapes }) => shapes.areas.map(([outline = []]) => [...outline])), borders: [] },
    prepare: (result, columns) => prepareRegions(result, columns, known),
  };
  return known;
}

/** The countries that come with Plotgres, as scripts/map-countries.ts writes them. */
export const allCountries = () => readCountries(shapes);
