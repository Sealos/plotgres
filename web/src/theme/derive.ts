import { contrast, leastDistance, type Lch, luminance, toHex, toLch } from "./color";
import type { Theme } from "./themes";

export type Mode = "light" | "dark";

/** The neutral colours of tokens.css, light and dark. A theme gives them its tint. tokens.test.ts compares them. */
export const neutrals = {
  frame: ["#e9e7e0", "#11100e"],
  sunken: ["#f4f3ee", "#191815"],
  surface: ["#ffffff", "#23211d"],
  background: ["#ffffff", "#23211d"],
  raised: ["#ffffff", "#2d2a25"],
  hover: ["#eeece6", "#302d28"],
  field: ["#f8f7f4", "#23211d"],
  "frame-hover": ["#dedbd2", "#262420"],
  control: ["#e6e3db", "#38342e"],
  "control-hover": ["#d9d5cb", "#453f37"],
  track: ["#f0eee8", "#312e29"],
  border: ["#e4e2dc", "#3b372f"],
  "control-border": ["#858074", "#8a8478"],
  text: ["#1d1b17", "#f0ede6"],
  "text-muted": ["#625e56", "#ada99e"],
} as const;

/** Those of tokens.css that mean something, so every theme has them. What a theme makes has to be readable with them. */
export const fixed = {
  success: ["#1d6b38", "#74cf93"],
  warning: ["#a04400", "#ffa25c"],
  danger: ["#a92318", "#ff9d8f"],
  "success-soft": ["#e2f1e6", "#1c3424"],
  "warning-soft": ["#fde8d8", "#40270f"],
  "danger-soft": ["#fbe9e6", "#3d221f"],
  "info-soft": ["#e1ebfb", "#1d2d47"],
  "syntax-keyword": ["#6137a6", "#bda4f5"],
  "syntax-string": ["#1d6b38", "#8fd3a5"],
  "syntax-number": ["#0850ab", "#8fbcf7"],
  "syntax-type": ["#04676b", "#63c9ce"],
} as const;

type Neutral = keyof typeof neutrals;

/** What a theme changes, by the names of tokens.css without `--color-`. */
export type Palette = Record<
  | Neutral
  | "rail"
  | "rail-hover"
  | "rail-text"
  | "on-rail"
  | "rail-accent"
  | "on-rail-accent"
  | "accent"
  | "accent-hover"
  | "accent-edge"
  | "accent-line"
  | "accent-soft"
  | "on-accent"
  | "link"
  | "emphasis"
  | "selected-mark"
  | "accent-outline"
  | "selection"
  | "on-selection"
  | "selected-code",
  string
>;

/** The contrasts of WCAG 2 for text, and for what has to be seen but not read. */
const readable = 4.5;
const visible = 3;

/** Makes a colour lighter or darker until it fits. If nothing does, it is white or black. */
function until({ l, c, h }: Lch, step: number, fits: (hex: string) => boolean): string {
  for (let lightness = l; ; lightness += step) {
    const hex = toHex({ l: lightness, c, h });
    if (fits(hex) || lightness < 0 || lightness > 1) {
      return hex;
    }
  }
}

const blackOrWhite = (on: string) => (contrast("#000000", on) >= contrast("#ffffff", on) ? "#000000" : "#ffffff");
const standsOut = (from: readonly string[], least: number) => (hex: string) =>
  from.every((other) => contrast(hex, other) >= least);

/** Works out the colours of a theme. Whatever its three colours are, every text can be read. */
export function derive(theme: Theme, mode: Mode): Palette {
  const dark = mode === "dark";
  const at = dark ? 1 : 0;
  const [accent, ground, rail] = [toLch(theme.accent), toLch(theme.ground), toLch(theme.rail)];
  const high = theme.contrast === "high";
  /** Away from the grounds: text gets lighter in the dark. */
  const away = dark ? 0.012 : -0.012;
  /** What is unlike the ink of Butter gets the hue of the accent, but not much of it. */
  const inkOfAccent = toHex({ l: 0.27, c: Math.min(0.045, accent.c), h: accent.h });

  // As strong as the ground is, compared with that of Butter.
  const tint = Math.min(2.4, ground.c / 0.0095);
  const tinted = (name: Neutral) => {
    const { l, c } = toLch(neutrals[name][at]);
    return { l, c: Math.min(0.05, c * tint), h: ground.h };
  };
  /** Never nearer to the text than in Butter, so that what is the same in every theme can be read on it too. */
  const groundOf = (name: Neutral) => {
    const before = luminance(neutrals[name][at]);
    return until(tinted(name), dark ? -0.001 : 0.001, (hex) =>
      dark ? luminance(hex) <= before : luminance(hex) >= before,
    );
  };

  const sheets = {
    frame: groundOf("frame"),
    sunken: groundOf("sunken"),
    surface: groundOf("surface"),
    background: groundOf("background"),
    raised: groundOf("raised"),
  };
  const others = {
    hover: groundOf("hover"),
    field: groundOf("field"),
    "frame-hover": groundOf("frame-hover"),
    control: groundOf("control"),
    "control-hover": groundOf("control-hover"),
    track: groundOf("track"),
  };
  const accentSoft = until(
    { l: dark ? 0.34 : 0.945, c: Math.min(dark ? 0.05 : 0.07, accent.c * (dark ? 0.42 : 0.6)), h: accent.h },
    -away,
    standsOut(
      [
        fixed.success,
        fixed.warning,
        fixed.danger,
        fixed["syntax-keyword"],
        fixed["syntax-string"],
        fixed["syntax-number"],
        fixed["syntax-type"],
      ].map((pair) => pair[at]),
      readable,
    ),
  );
  const onSheets = standsOut(Object.values(sheets), visible);
  const softs = [fixed["success-soft"], fixed["warning-soft"], fixed["danger-soft"], fixed["info-soft"]].map(
    (pair) => pair[at],
  );
  const texts = [
    ...Object.values(sheets),
    others.hover,
    others.field,
    others["frame-hover"],
    others.control,
    accentSoft,
    ...softs,
  ];

  const text = high
    ? dark
      ? "#ffffff"
      : "#000000"
    : until(tinted("text"), away, standsOut([...texts, others["control-hover"]], readable));
  const muted = high ? { l: dark ? 0.86 : 0.36, c: 0.01 * Math.min(1, tint), h: ground.h } : tinted("text-muted");
  const border = high ? toHex({ l: dark ? 0.5 : 0.72, c: 0, h: 0 }) : toHex(tinted("border"));
  const controlBorder = high ? { l: dark ? 0.8 : 0.4, c: 0, h: 0 } : tinted("control-border");

  // Always dark, so that the bar is a frame in light and dark.
  const railGround = toHex({
    l: Math.min(dark ? 0.17 : 0.36, rail.l),
    c: Math.min(0.09, rail.c) * (dark ? 0.7 : 1),
    h: rail.h,
  });
  const railHover = toHex({ l: toLch(railGround).l + 0.09, c: Math.min(0.09, rail.c), h: rail.h });
  const onRail = standsOut([railGround, railHover], readable);
  const railText = until({ l: 0.74, c: Math.min(0.03, rail.c), h: rail.h }, 0.012, onRail);

  const readsInk = contrast(inkOfAccent, theme.accent) >= readable;
  const onAccent = readsInk ? inkOfAccent : blackOrWhite(theme.accent);
  const hasInk = onAccent !== "#ffffff";
  const accentHover = until(
    { l: accent.l + (hasInk && dark ? 0.04 : hasInk ? -0.045 : -0.05), c: accent.c * 1.12, h: accent.h },
    hasInk ? 0.01 : -0.01,
    standsOut([onAccent], readable),
  );
  // It also differs from the other icons, which have no other colour in a theme without hues.
  const onRailBrighter = (hex: string) =>
    onRail(hex) && luminance(hex) > luminance(railText) && contrast(hex, railText) >= 1.25;
  const brighter = until(accent, 0.012, onRailBrighter);
  const railAccent = onRailBrighter(brighter) ? brighter : "#ffffff";

  const accentEdge = until(
    { l: dark ? Math.max(0.75, accent.l) : 0.55, c: Math.min(0.12, accent.c * 1.1), h: accent.h },
    away,
    onSheets,
  );
  /** Whether what is filled with the accent looks like the sheet around it. Pastel yellow on white has 1.28, which is enough. */
  const isHidden = [sheets.surface, sheets.raised].some((sheet) => contrast(theme.accent, sheet) < 1.2);
  /** Whether the accent is no more than another grey, so that its ground does not say that something is selected. */
  const isGrey = high || toLch(accentSoft).c < 0.02;
  return {
    ...sheets,
    ...others,
    border,
    "control-border": until(controlBorder, away, onSheets),
    text,
    "text-muted": until(muted, away, standsOut(texts, readable)),
    rail: railGround,
    "rail-hover": railHover,
    "rail-text": railText,
    "on-rail": "#ffffff",
    "rail-accent": railAccent,
    "on-rail-accent": contrast(onAccent, railAccent) >= readable ? onAccent : railGround,
    accent: theme.accent,
    "accent-hover": accentHover,
    "accent-edge": accentEdge,
    "accent-line": toHex({
      l: dark ? Math.max(0.75, accent.l) : Math.min(accent.l - 0.09, 0.8),
      c: accent.c * 1.05,
      h: accent.h,
    }),
    "accent-soft": accentSoft,
    "on-accent": onAccent,
    link: until(
      {
        l: dark ? Math.max(0.8, Math.min(accent.l, 0.92)) : 0.46,
        c: dark ? accent.c : accent.c < 0.02 ? 0 : Math.max(0.05, Math.min(0.13, accent.c * 1.2)),
        h: accent.h,
      },
      away,
      standsOut(texts, readable),
    ),
    emphasis: dark ? accentEdge : inkOfAccent,
    "selected-mark": isGrey ? accentEdge : "transparent",
    "accent-outline": isHidden ? accentEdge : "transparent",
    selection: isHidden ? accentEdge : theme.accent,
    "on-selection": isHidden ? blackOrWhite(accentEdge) : onAccent,
    "selected-code": text,
  };
}

/** Whether somebody could take the accent for the colour of warnings, in light or dark. */
export const looksLikeWarning = (accent: string) => fixed.warning.some((warning) => leastDistance(warning, accent) < 8);

/** The variables of a theme for a style, each with its light and its dark value. */
export function variablesOf(theme: Theme): Record<string, string> {
  const [light, dark] = [derive(theme, "light"), derive(theme, "dark")];
  return Object.fromEntries(
    Object.entries(light).map(([name, value]) => [
      `--color-${name}`,
      `light-dark(${value}, ${dark[name as keyof Palette]})`,
    ]),
  );
}
