import type { ChartColors } from "./options";

/** Lets the browser turn colours of CSS into those of a canvas, for the theme of `parent`. `done` ends it. */
export function colorReader(parent: HTMLElement) {
  const probe = document.createElement("span");
  // With reduced motion, base.css gives every element a very short transition instead of
  // none. The colour would then still be the one before, for every variable.
  probe.style.setProperty("transition", "none", "important");
  parent.append(probe);
  return {
    read: (variable: string) => {
      probe.style.color = `var(${variable})`;
      return getComputedStyle(probe).color;
    },
    font: () => getComputedStyle(probe).fontFamily,
    done: () => {
      probe.remove();
    },
  };
}

export function readColors(parent: HTMLElement): ChartColors {
  const { read, font, done } = colorReader(parent);
  const colors: ChartColors = {
    series: {
      1: read("--chart-1"),
      2: read("--chart-2"),
      3: read("--chart-3"),
      4: read("--chart-4"),
      5: read("--chart-5"),
      6: read("--chart-6"),
      7: read("--chart-7"),
      8: read("--chart-8"),
      other: read("--chart-other"),
    },
    surface: read("--color-surface"),
    text: read("--color-text"),
    muted: read("--color-text-muted"),
    line: read("--color-border"),
    axis: read("--color-control-border"),
    font: font(),
  };
  done();
  return colors;
}
