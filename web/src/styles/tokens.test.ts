import { describe, expect, it } from "vitest";

import { alike } from "../charts/colors";
import { mostShade } from "../charts/shades";
import { tints } from "../charts/treeColors";
import shell from "../shell/AppShell.module.css?raw";
import { derive, fixed, type Mode, neutrals, variablesOf } from "../theme/derive";
import { defaultTheme, readyThemes, type Theme } from "../theme/themes";
import css from "./tokens.css?raw";

type Vector = [number, number, number];

/** A colour as tokens.css has it, which is that of Butter. */
function original(name: string, mode: Mode): string {
  const match = new RegExp(`--${name}: light-dark\\((#\\w{6}), (#\\w{6})\\)`).exec(css);
  const value = match?.[mode === "light" ? 1 : 2];
  if (value === undefined) {
    throw new Error(`tokens.css has no colour --${name}`);
  }
  return value;
}

function linear(hex: string): Vector {
  const channel = (start: number) => {
    const value = parseInt(hex.slice(start, start + 2), 16) / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  };
  return [channel(1), channel(3), channel(5)];
}

const dot = ([a, b, c]: Vector, [x, y, z]: Vector) => a * x + b * y + c * z;
const multiply = ([a, b, c]: [Vector, Vector, Vector], v: Vector): Vector => [dot(a, v), dot(b, v), dot(c, v)];

/** WCAG 2 contrast ratio. */
function contrast(a: string, b: string): number {
  const luminance = (hex: string) => dot([0.2126, 0.7152, 0.0722], linear(hex));
  const [dark, light] = [luminance(a), luminance(b)].sort((x, y) => x - y) as [number, number];
  return (light + 0.05) / (dark + 0.05);
}

// Machado, Oliveira and Fernandes (2009), severity 1.
const visions: Record<string, [Vector, Vector, Vector]> = {
  protanopia: [
    [0.152286, 1.052583, -0.204868],
    [0.114503, 0.786281, 0.099216],
    [-0.003882, -0.048116, 1.051998],
  ],
  deuteranopia: [
    [0.367322, 0.860646, -0.227968],
    [0.280085, 0.672501, 0.047413],
    [-0.01182, 0.04294, 0.968881],
  ],
  tritanopia: [
    [1.255528, -0.076749, -0.178779],
    [-0.078411, 0.930809, 0.147602],
    [0.004733, 0.691367, 0.3039],
  ],
  full: [
    [1, 0, 0],
    [0, 1, 0],
    [0, 0, 1],
  ],
};

/** Distance in OKLab, times 100, as seen with a type of vision. */
function distance(a: string, b: string, vision: [Vector, Vector, Vector]): number {
  const lab = (hex: string) => {
    const seen = multiply(vision, linear(hex)).map((value) => Math.min(Math.max(value, 0), 1)) as Vector;
    const cones = multiply(
      [
        [0.4122214708, 0.5363325363, 0.0514459929],
        [0.2119034982, 0.6806995451, 0.1073969566],
        [0.0883024619, 0.2817188376, 0.6299787005],
      ],
      seen,
    ).map(Math.cbrt) as Vector;
    return multiply(
      [
        [0.2104542553, 0.793617785, -0.0040720468],
        [1.9779984951, -2.428592205, 0.4505937099],
        [0.0259040371, 0.7827717662, -0.808675766],
      ],
      cones,
    );
  };
  const [l1, a1, b1] = lab(a);
  const [l2, a2, b2] = lab(b);
  return Math.hypot(l1 - l2, a1 - a2, b1 - b2) * 100;
}

/** What color-mix makes of two colours in sRGB. */
function mixed(one: string, other: string, share: number): string {
  const part = (hex: string, start: number) => parseInt(hex.slice(start, start + 2), 16);
  return `#${[1, 3, 5]
    .map((start) =>
      Math.round(part(one, start) * share + part(other, start) * (1 - share))
        .toString(16)
        .padStart(2, "0"),
    )
    .join("")}`;
}

/** The colours on the screen with a theme. What it does not change is as in tokens.css. */
function tokensOf(theme: Theme, mode: Mode): (name: string) => string {
  const derived: Record<string, string> = theme === readyThemes[defaultTheme] ? {} : derive(theme, mode);
  return (name) => derived[name.replace(/^color-/, "")] ?? original(name, mode);
}

const onSurfaces = ["background", "frame", "sunken", "surface", "raised"];
/** Texts and the grounds that they are on. */
const texts: readonly (readonly [text: string, ground: string])[] = [
  ...["text", "text-muted", "link", "danger", "success", "warning"].flatMap((text) =>
    [...onSurfaces, "hover", "accent-soft"].map((surface): [string, string] => [text, surface]),
  ),
  ["rail-text", "rail"],
  ["rail-text", "rail-hover"],
  ["on-rail", "rail-hover"],
  ["rail-accent", "rail"],
  ["rail-accent", "rail-hover"],
  ["on-rail-accent", "rail-accent"],
  ["text", "control-hover"],
  ["text", "field"],
  ["text", "frame-hover"],
  // The grounds of cells in a table, also for links.
  ...["danger-soft", "warning-soft", "success-soft", "info-soft", "control"].flatMap((ground): [string, string][] => [
    ["text", ground],
    ["link", ground],
  ]),
  ["text-muted", "control"],
  ["on-accent", "accent"],
  ["on-selection", "selection"],
  ["on-accent", "accent-hover"],
  ["on-danger", "danger"],
  ["on-danger", "danger-hover"],
  ...["success", "warning", "danger"].flatMap((tone): [string, string][] => [
    [tone, `${tone}-soft`],
    ["text", `${tone}-soft`],
    ["text-muted", `${tone}-soft`],
  ]),
];
const syntax = ["keyword", "string", "number", "type"].flatMap((part) =>
  ["surface", "sunken", "accent-soft"].map((ground) => [part, ground] as const),
);
const series = Array.from({ length: 8 }, (_, index) => `chart-${String(index + 1)}`);

/** Every pair that is not told apart well enough, for all rules that depend on the theme. */
function problemsOf(theme: Theme, mode: Mode): string[] {
  const token = tokensOf(theme, mode);
  const problems: string[] = [];
  const need = (one: string, other: string, least: number) => {
    const found = contrast(token(one), token(other));
    if (!(found >= least)) {
      problems.push(`${mode}: ${one} on ${other} has ${found.toFixed(2)}, not ${String(least)}`);
    }
  };
  for (const [text, ground] of texts) {
    need(`color-${text}`, `color-${ground}`, 4.5);
  }
  for (const [part, ground] of syntax) {
    need(`syntax-${part}`, `color-${ground}`, 4.5);
  }
  for (const surface of onSurfaces) {
    for (const part of ["control-border", "emphasis", "accent-edge"]) {
      need(`color-${part}`, `color-${surface}`, 3);
    }
  }
  for (const color of series) {
    need(color, "color-surface", 3);
  }
  // The current page is brighter than the other icons, and not only another colour.
  need("color-rail-accent", "color-rail-text", 1.25);
  if (contrast(token("color-rail-accent"), "#000000") <= contrast(token("color-rail-text"), "#000000")) {
    problems.push(`${mode}: the current icon is dimmer than the others`);
  }
  // What is filled with the accent, what is selected in a text and in a list: each is seen without a hue.
  for (const sheet of ["surface", "raised"]) {
    need("color-selection", `color-${sheet}`, 1.2);
    if (contrast(token("color-accent"), token(`color-${sheet}`)) < 1.2) {
      need("color-accent-outline", `color-${sheet}`, 3);
    }
  }
  if (derive(theme, mode)["selected-mark"] !== "transparent") {
    for (const surface of [...onSurfaces, "accent-soft"]) {
      need("color-selected-mark", `color-${surface}`, surface === "accent-soft" ? 2.5 : 3);
    }
  }
  need("color-selected-code", "color-accent-soft", 4.5);
  // The strongest shades of a pivot table and of cohorts, with their numbers.
  for (const color of ["chart-1", "chart-8"]) {
    const found = contrast(token("color-text"), mixed(token(color), token("chart-ground"), mostShade / 100));
    if (found < 4.5) {
      problems.push(`${mode}: numbers on the strongest shade of ${color} have ${found.toFixed(2)}`);
    }
  }
  // A map: the land on its ground, which is the sheet, never less than in Butter.
  need("map-land", "color-surface", contrast(original("map-land", mode), original("color-surface", mode)) - 0.01);
  return problems;
}

const themes = Object.values(readyThemes).flatMap((theme) =>
  (["light", "dark"] as const).map((mode) => ({ name: theme.name, mode, theme })),
);

describe.each(themes)("$name, $mode", ({ theme, mode }) => {
  const token = tokensOf(theme, mode);

  it("has texts that can be read, and marks that can be seen", () => {
    expect(problemsOf(theme, mode)).toEqual([]);
  });

  // The ring is drawn inside the item, on its background.
  it("shows the focus on the current navigation item", () => {
    const rule = /\.item:focus-visible \{[^}]*outline-color: var\(--([\w-]+)\)/.exec(shell);
    const ring = token(rule?.[1] ?? "color-emphasis");
    expect(contrast(ring, token("color-rail-hover"))).toBeGreaterThanOrEqual(3);
  });

  it("does not let a warning look like the accent", () => {
    for (const vision of Object.values(visions)) {
      expect(distance(token("color-warning"), token("color-accent"), vision)).toBeGreaterThanOrEqual(8);
    }
  });
});

// The same in every theme.
describe.each<Mode>(["light", "dark"])("charts, %s", (mode) => {
  const colors = series.map((name) => original(name, mode));

  it("keeps neighbouring series apart for every type of colour vision", () => {
    for (const [index, color] of colors.slice(1).entries()) {
      const previous = colors[index] ?? "";
      for (const [name, vision] of Object.entries(visions)) {
        expect(distance(previous, color, vision), `${previous} and ${color}, ${name}`).toBeGreaterThanOrEqual(
          name === "full" ? 15 : 8,
        );
      }
    }
  });

  // Groups get their colours by name, so any two of them can meet.
  it("keeps all others apart, except for those that are never given together", () => {
    const isKnown = (a: number, b: number) => alike.some(([one, other]) => one === a + 1 && other === b + 1);
    for (const [a, color] of colors.entries()) {
      for (const [b, other] of colors.entries()) {
        if (a < b && !isKnown(a, b)) {
          for (const [name, vision] of Object.entries(visions)) {
            expect(distance(color, other, vision), `${color} and ${other}, ${name}`).toBeGreaterThanOrEqual(
              name === "full" ? 15 : 8,
            );
          }
        }
      }
    }
  });
});

describe("themes", () => {
  it.each<Mode>(["light", "dark"])("start from the colours of tokens.css, %s", (mode) => {
    const at = mode === "light" ? 0 : 1;
    for (const [name, pair] of Object.entries(neutrals)) {
      expect([name, pair[at]]).toEqual([name, original(`color-${name}`, mode)]);
    }
    for (const [name, pair] of Object.entries(fixed)) {
      expect([name, pair[at]]).toEqual([name, original(name.startsWith("syntax-") ? name : `color-${name}`, mode)]);
    }
  });

  it("change only variables that exist, and none that means something", () => {
    for (const theme of Object.values(readyThemes)) {
      for (const name of Object.keys(variablesOf(theme))) {
        expect(css).toContain(`  ${name}: `);
        expect(name).not.toMatch(/success|warning|danger|info|chart|map|syntax/);
      }
    }
  });

  it("have values that public/theme.js accepts", () => {
    for (const value of Object.values(variablesOf(readyThemes.ink))) {
      expect(value).toMatch(/^light-dark\((#[0-9a-f]{6}|transparent), (#[0-9a-f]{6}|transparent)\)$/);
    }
  });

  it.each(Object.values(readyThemes).filter(({ contrast: kind }) => kind === "normal"))(
    "have their own accent on the rail too: $name",
    (theme) => {
      expect(derive(theme, "light")["rail-accent"]).toBe(theme.accent);
    },
  );

  it("mark what is selected if their accent is only a grey", () => {
    const marks = (theme: Theme) => derive(theme, "light")["selected-mark"] !== "transparent";
    expect(
      Object.entries(readyThemes)
        .filter(([, theme]) => marks(theme))
        .map(([name]) => name),
    ).toEqual(["ink"]);
    expect(marks({ ...readyThemes.fjord, accent: "#808080" })).toBe(true);
  });

  it("have an outline around what is filled with an accent that is almost the ground", () => {
    const outlined = (theme: Theme) =>
      (["light", "dark"] as const).filter((mode) => derive(theme, mode)["accent-outline"] !== "transparent");
    for (const theme of Object.values(readyThemes)) {
      expect([theme.name, outlined(theme)]).toEqual([theme.name, theme.name === "Ink" ? ["dark"] : []]);
    }
    expect(outlined({ ...readyThemes.fjord, accent: "#ffffff" })).toEqual(["light"]);
  });

  it("can be read whatever somebody chooses", () => {
    let state = 184;
    const random = () => {
      // mulberry32, always from the same start
      state = (state + 0x6d2b79f5) | 0;
      let mixed = Math.imul(state ^ (state >>> 15), 1 | state);
      mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
      return ((mixed ^ (mixed >>> 14)) >>> 0) / 2 ** 32;
    };
    const color = () =>
      `#${Math.floor(random() * 2 ** 24)
        .toString(16)
        .padStart(6, "0")}`;
    const edges = ["#000000", "#ffffff", "#ff0000", "#00ff00", "#0000ff", "#ffff00", "#808080"];
    const chosen: Theme[] = [
      ...edges.flatMap((accent) =>
        edges.map((ground) => ({ name: "", accent, ground, rail: ground, contrast: "normal" as const })),
      ),
      ...Array.from({ length: 500 }, () => ({
        name: "",
        accent: color(),
        ground: color(),
        rail: color(),
        contrast: random() < 0.25 ? ("high" as const) : ("normal" as const),
      })),
    ];
    const problems = chosen.flatMap((theme) =>
      (["light", "dark"] as const).flatMap((mode) =>
        problemsOf(theme, mode).map(
          (problem) => `${theme.accent} ${theme.ground} ${theme.rail} ${theme.contrast}, ${problem}`,
        ),
      ),
    );
    expect(problems).toEqual([]);
  });
});

describe("the areas of treemaps", () => {
  it.each(["light", "dark"] as const)("have texts that can be read on every level: %s", (mode) => {
    for (const name of [...series, "chart-other"]) {
      const color = original(name, mode);
      expect([name, contrast(original(name.replace("chart-", "chart-on-"), mode), color) >= 4.5]).toEqual([name, true]);
      for (const tint of tints.slice(1)) {
        expect([
          name,
          tint,
          contrast(original("chart-ink", mode), mixed(color, original("chart-ground", mode), tint / 100)) >= 4.5,
        ]).toEqual([name, tint, true]);
      }
    }
  });
});
