import { gridColumns } from "../dashboards/grid";

/** Where a card is on the dashboard, and what it needs on paper. */
export interface LaidCard {
  key: string;
  x: number;
  y: number;
  width: number;
  height: number;
  /** How many of the 12 columns it needs on a sheet to be read. */
  needs: number;
  /** About how high it gets on a sheet, in pixels. */
  paperHeight: number;
}

export interface SheetPlace {
  key: string;
  /** Lines of a CSS grid, from 1. */
  column: number;
  span: number;
  row: number;
  rows: number;
}

/** Cards that stand together on one page. */
export type Band = readonly SheetPlace[];

/** What fits on a page with the usual margins, also on one of Letter, which is the lower one. */
export const pageHeight = 930;

/** The rows of the grid that no card crosses separate the bands. */
function split(cards: readonly LaidCard[]): LaidCard[][] {
  const bands: LaidCard[][] = [];
  let bottom = -1;
  for (const card of cards) {
    const last = bands.at(-1);
    if (last === undefined || card.y >= bottom) {
      bands.push([card]);
    } else {
      last.push(card);
    }
    bottom = Math.max(bottom, card.y + card.height);
  }
  return bands;
}

const overlap = (a: LaidCard, b: LaidCard) => a.x < b.x + b.width && b.x < a.x + a.width;

/** How high a band gets if its cards keep their places. */
function heightOf(band: readonly LaidCard[]): number {
  const bottoms = new Map<LaidCard, number>();
  for (const card of band) {
    const above = band
      .filter((other) => other.y + other.height <= card.y && overlap(card, other))
      .map((other) => bottoms.get(other) ?? 0);
    bottoms.set(card, Math.max(0, ...above) + card.paperHeight);
  }
  return Math.max(...bottoms.values());
}

/** As on the dashboard. Only the lines where a card begins or ends are kept, and each is as high as its cards. */
function inPlace(band: readonly LaidCard[]): Band {
  const lines = [...new Set(band.flatMap(({ y, height }) => [y, y + height]))].sort((a, b) => a - b);
  return band.map(({ key, x, y, width, height }) => ({
    key,
    column: x + 1,
    span: width,
    row: lines.indexOf(y) + 1,
    rows: lines.indexOf(y + height) - lines.indexOf(y),
  }));
}

/** One line after the other, each as wide as the sheet. */
function inLines(band: readonly LaidCard[]): Band[] {
  const lines: { card: LaidCard; span: number }[][] = [];
  let room = 0;
  for (const card of band) {
    const span = Math.min(Math.max(card.width, card.needs), gridColumns);
    const line = lines.at(-1);
    if (line === undefined || span > room) {
      lines.push([{ card, span }]);
      room = gridColumns - span;
    } else {
      line.push({ card, span });
      room -= span;
    }
  }
  return lines.map((line) => {
    let left = gridColumns - line.reduce((sum, { span }) => sum + span, 0);
    let column = 1;
    return line.map(({ card: { key }, span }, index) => {
      const more = Math.ceil(left / (line.length - index));
      left -= more;
      const place = { key, column, span: span + more, row: 1, rows: 1 };
      column += place.span;
      return place;
    });
  });
}

/**
 * Lays the cards of a dashboard on sheets of paper. They keep their places wherever they can be read there. A sheet is about half
 * as wide as a screen, so the others move below each other, in reading order.
 */
export function bandsOf(cards: readonly LaidCard[]): Band[] {
  const inOrder = [...cards].sort((a, b) => a.y - b.y || a.x - b.x);
  return split(inOrder).flatMap((band) =>
    band.every(({ width, needs }) => width >= needs) && heightOf(band) <= pageHeight ? [inPlace(band)] : inLines(band),
  );
}
