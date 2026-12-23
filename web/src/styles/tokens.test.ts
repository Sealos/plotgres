import { describe, expect, it } from "vitest";

import { alike } from "../charts/colors";
import shell from "../shell/AppShell.module.css?raw";
import css from "./tokens.css?raw";

type Theme = "light" | "dark";
type Vector = [number, number, number];

function token(name: string, theme: Theme): string {
  const match = new RegExp(`--${name}: light-dark\\((#\\w{6}), (#\\w{6})\\)`).exec(css);
  const value = match?.[theme === "light" ? 1 : 2];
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
  protanopia: [[0.152286, 1.052583, -0.204868], [0.114503, 0.786281, 0.099216], [-0.003882, -0.048116, 1.051998]],
  deuteranopia: [[0.367322, 0.860646, -0.227968], [0.280085, 0.672501, 0.047413], [-0.01182, 0.04294, 0.968881]],
  tritanopia: [[1.255528, -0.076749, -0.178779], [-0.078411, 0.930809, 0.147602], [0.004733, 0.691367, 0.3039]],
  full: [[1, 0, 0], [0, 1, 0], [0, 0, 1]],
};

/** Distance in OKLab, times 100, as seen with a type of vision. */
function distance(a: string, b: string, vision: [Vector, Vector, Vector]): number {
  const lab = (hex: string) => {
    const seen = multiply(vision, linear(hex)).map((value) => Math.min(Math.max(value, 0), 1)) as Vector;
    const cones = multiply(
      [[0.4122214708, 0.5363325363, 0.0514459929], [0.2119034982, 0.6806995451, 0.1073969566], [0.0883024619, 0.2817188376, 0.6299787005]],
      seen,
    ).map(Math.cbrt) as Vector;
    return multiply(
      [[0.2104542553, 0.793617785, -0.0040720468], [1.9779984951, -2.428592205, 0.4505937099], [0.0259040371, 0.7827717662, -0.808675766]],
      cones,
    );
  };
  const [l1, a1, b1] = lab(a);
  const [l2, a2, b2] = lab(b);
  return Math.hypot(l1 - l2, a1 - a2, b1 - b2) * 100;
}

describe.each<Theme>(["light", "dark"])("%s theme", (theme) => {
  const onSurfaces = ["background", "frame", "sunken", "surface", "raised"];

  it.each([
    ...["text", "text-muted", "link", "danger", "success", "warning"].flatMap((text) =>
      [...onSurfaces, "hover", "accent-soft"].map((surface): [string, string] => [text, surface]),
    ),
    ["rail-text", "rail"],
    ["rail-text", "rail-hover"],
    ["text", "control-hover"],
    // The grounds of cells in a table, also for links.
    ...["danger-soft", "warning-soft", "success-soft", "info-soft", "control"].flatMap((ground): [string, string][] => [["text", ground], ["link", ground]]),
    ["text-muted", "control"],
    ["on-accent", "accent"],
    ["on-accent", "accent-hover"],
    ["on-danger", "danger"],
    ["on-danger", "danger-hover"],
    ...["success", "warning", "danger"].flatMap((tone): [string, string][] => [
      [tone, `${tone}-soft`],
      ["text", `${tone}-soft`],
      ["text-muted", `${tone}-soft`],
    ]),
  ])("%s is readable on %s", (text, surface) => {
    expect(contrast(token(`color-${text}`, theme), token(`color-${surface}`, theme))).toBeGreaterThanOrEqual(4.5);
  });

  it.each(["keyword", "string", "number", "type"])("%s in SQL is readable, also when selected", (part) => {
    for (const surface of ["surface", "sunken", "accent-soft"]) {
      expect(contrast(token(`syntax-${part}`, theme), token(`color-${surface}`, theme))).toBeGreaterThanOrEqual(4.5);
    }
  });

  // The accent itself is not here: pastel yellow does not stand out on white, so
  // what is filled with it has the edge around it.
  it.each(["control-border", "emphasis", "accent-edge"])("%s is visible on every surface", (part) => {
    for (const surface of onSurfaces) {
      expect(contrast(token(`color-${part}`, theme), token(`color-${surface}`, theme))).toBeGreaterThanOrEqual(3);
    }
  });

  // The ring is drawn inside the item, on its background.
  it("shows the focus on the current navigation item", () => {
    const rule = /\.item:focus-visible \{[^}]*outline-color: var\(--([\w-]+)\)/.exec(shell);
    const ring = token(rule?.[1] ?? "color-emphasis", theme);
    expect(contrast(ring, token("color-rail-hover", theme))).toBeGreaterThanOrEqual(3);
  });

  it("does not let a warning look like the accent", () => {
    for (const vision of Object.values(visions)) {
      expect(distance(token("color-warning", theme), token("color-accent", theme), vision)).toBeGreaterThanOrEqual(8);
    }
  });

  const series = Array.from({ length: 8 }, (_, index) => token(`chart-${String(index + 1)}`, theme));

  it("draws every series visibly", () => {
    for (const color of series) {
      expect(contrast(color, token("color-surface", theme))).toBeGreaterThanOrEqual(3);
    }
  });

  it("keeps neighbouring series apart for every type of colour vision", () => {
    for (const [index, color] of series.slice(1).entries()) {
      const previous = series[index] ?? "";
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
    for (const [a, color] of series.entries()) {
      for (const [b, other] of series.entries()) {
        if (a < b && !isKnown(a, b)) {
          for (const [name, vision] of Object.entries(visions)) {
            expect(distance(color, other, vision), `${color} and ${other}, ${name}`).toBeGreaterThanOrEqual(name === "full" ? 15 : 8);
          }
        }
      }
    }
  });
});
