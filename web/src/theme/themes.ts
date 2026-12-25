/** What a theme is made of. All other colours are worked out from it, see derive.ts. The colours are written like #a8d1f7. */
export interface Theme {
  name: string;
  /** Fills what people act on, and marks where they are. */
  accent: string;
  /** Tints the grounds and the lines. Only its hue and its strength count, not how light it is. */
  ground: string;
  /** The bar at the left. */
  rail: string;
  contrast: "normal" | "high";
}

/** Everybody has these. The server knows their names, see internal/themes. */
export const readyThemes = {
  // What tokens.css has. Nobody derives it, except for whoever starts a theme from it.
  butter: { name: "Butter", accent: "#fbe38e", ground: "#e9e7e0", rail: "#211f1a", contrast: "normal" },
  fjord: { name: "Fjord", accent: "#a8d1f7", ground: "#dfe7ee", rail: "#14263c", contrast: "normal" },
  meadow: { name: "Meadow", accent: "#b5e0a9", ground: "#e2e9df", rail: "#17291d", contrast: "normal" },
  lilac: { name: "Lilac", accent: "#d3c1fa", ground: "#e7e4ee", rail: "#271f3b", contrast: "normal" },
  rose: { name: "Rose", accent: "#f9bdd2", ground: "#eee4e7", rail: "#361b27", contrast: "normal" },
  ink: { name: "Ink", accent: "#2b2b2b", ground: "#e8e8e8", rail: "#000000", contrast: "high" },
} as const satisfies Record<string, Theme>;

export type ReadyTheme = keyof typeof readyThemes;
export const defaultTheme: ReadyTheme = "butter";
