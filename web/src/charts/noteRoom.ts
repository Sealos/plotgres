import { type RefObject, use, useLayoutEffect, useState } from "react";

import { textWidth } from "./names";
import { numberParts } from "./numberParts";
import { PaperContext } from "./paper";

/** The space between two parts, in pixels: --space-1. */
const between = 4;
/** The size of a number that is comfortable to read, in letters of a note: 1.25rem. */
const comfortable = 5 / 3;

/** The room of a large number and its note, in pixels. */
export interface Room {
  width: number;
  height: number;
  /** What each of the less important parts below the note needs. */
  rest: readonly number[];
  /** The size of the letters of a note. */
  letters: number;
}

/**
 * The room in an element whose size its content does not change, and undefined on paper, which has room for everything. `rest` is what
 * its parts with `data-rest` need, the space between them included. `content` changes when they do. On the dashboard of a phone, a card can
 * be as high as its content: with `growsOnPhones`, there is no limit then.
 */
export function useRoom(
  element: RefObject<HTMLElement | null>,
  { content = "", growsOnPhones = false }: { content?: string; growsOnPhones?: boolean } = {},
): Room | undefined {
  const isPaper = use(PaperContext) !== undefined;
  const [room, setRoom] = useState<Room>();
  useLayoutEffect(() => {
    const { current } = element;
    if (isPaper || current === null) {
      return;
    }
    const measure = () => {
      const { clientWidth: width, clientHeight } = current;
      const grows = growsOnPhones && window.matchMedia("(width < 48rem)").matches;
      const inRem = Number.parseFloat(getComputedStyle(current).getPropertyValue("--text-label")) || 0.75;
      const next: Room = {
        width,
        height: grows ? Infinity : clientHeight,
        rest: [...current.querySelectorAll<HTMLElement>("[data-rest]")].map(
          ({ offsetHeight }) => offsetHeight + between,
        ),
        letters: inRem * (Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16),
      };
      const isSame = (before: Room | undefined) =>
        before?.width === next.width &&
        before.height === next.height &&
        before.rest.join() === next.rest.join() &&
        before.letters === next.letters;
      // Without a size, nothing is on the screen yet.
      setRoom((before) => (width === 0 || clientHeight === 0 ? undefined : isSame(before) ? before : next));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(current);
    return () => {
      observer.disconnect();
    };
  }, [element, isPaper, content, growsOnPhones]);
  return room;
}

/** The line height of a note, and what is beside its text, both in its letters. FigureNote.module.css has the same. */
const line = 1.35;
const beside = 1;
const lineOfNumber = 1.1;
/** More lines than this are a text, and no note. */
const mostLines = 4;

/** Measures texts without drawing them. Undefined where there is no such canvas. Then the widths are those of textWidth, for letters of 12 pixels. */
const ruler = typeof OffscreenCanvas === "undefined" ? undefined : new OffscreenCanvas(1, 1).getContext("2d");

/** How many lines a text takes in letters of this size and weight. */
export function linesOf(text: string, width: number, letters: number, weight = 600): number {
  if (ruler) {
    ruler.font = `${String(weight)} ${String(letters)}px ${getComputedStyle(document.body).fontFamily}`;
  }
  const widthOf = (words: string) =>
    ruler ? Math.ceil(ruler.measureText(words).width) : (textWidth(words) * letters) / 12;
  let [lines, last] = [1, ""];
  for (const word of text.split(" ")) {
    const next = last === "" ? word : `${last} ${word}`;
    if (widthOf(next) <= width) {
      last = next;
    } else {
      lines += (last === "" ? 0 : 1) + Math.ceil(widthOf(word) / width) - 1;
      last = word;
    }
  }
  return lines;
}

/** How many lines a number takes, which breaks as LongNumber does. `digit` is how wide a digit is, for its height. */
export function linesOfNumber(text: string, width: number, digit: number, size: number): number {
  const most = Math.max(Math.floor(width / (digit * size) + 0.01), 1);
  let [lines, last] = [1, 0];
  for (const { length } of numberParts(text)) {
    if (last + length <= most) {
      last += length;
    } else {
      const full = Math.ceil(length / most) - 1;
      lines += (last === 0 ? 0 : 1) + full;
      last = length - full * most;
    }
  }
  return lines;
}

/** How high a number is that is as large as its width allows, but no larger than is comfortable to read. */
export function heightOfNumber(
  text: string,
  width: number,
  digit: number,
  lineHeight: number,
  letters: number,
): number {
  const size = Math.min(Math.max(width / (text.length * digit), letters), letters * comfortable);
  return size * lineHeight * linesOfNumber(text, width, digit, size);
}

/**
 * Which form of a note leaves room for the number: the whole sentence, or a shorter one. One is there in any case, because a
 * number that needs a warning is worse without it than smaller. `texts` begin with the whole sentence.
 */
export function fitNote(
  texts: readonly string[],
  room: Room | undefined,
  number: number,
): { form: number; height: number } {
  if (room === undefined) {
    return { form: 0, height: 0 };
  }
  const { width, height, letters } = room;
  const forms = texts.map((text) => linesOf(text, width - beside * letters, letters));
  const found = forms.findIndex((lines) => lines <= mostLines && lines * line * letters + number <= height);
  // Of those that are as low as the last one, the first says the most.
  const form = found < 0 ? forms.indexOf(forms.at(-1) ?? 1) : found;
  return { form, height: Math.ceil((forms[form] ?? 1) * line * letters) };
}

/**
 * The note of a large number, how large the number is beside it, as a value of CSS, and how many of the parts below them fit as a whole.
 * `digit` is how wide a digit is, for its height.
 */
export function sizeWithNote(
  texts: readonly string[],
  text: string,
  room: Room | undefined,
  digit: number,
): { form: number; size: string; shown: number } {
  const number = room === undefined ? 0 : heightOfNumber(text, room.width, digit, lineOfNumber, room.letters);
  const { form, height } = fitNote(texts, room, between + number);
  const fitting = `${(100 / (Math.max(text.length, 6) * digit)).toFixed(1)}cqi`;
  const { rest = [], letters = 12 } = room ?? {};
  const left = room === undefined ? 0 : room.height - height - between;
  const sums = rest.map((_, index) => rest.slice(0, index + 1).reduce((sum, each) => sum + each, 0));
  const shown = room === undefined ? Infinity : sums.filter((sum) => sum <= left - number).length;
  const isWhole = shown >= rest.length;
  // It grows only into room that nothing else needs. The number and its note come first, and then what is below them, from the top.
  const size = isWhole
    ? (left - (sums.at(-1) ?? 0)) / lineOfNumber
    : Math.min(comfortable * letters, left / lineOfNumber);
  return {
    form,
    shown,
    size: `clamp(0.75rem, min(${fitting}, ${isWhole ? "45cqb, " : ""}${size.toFixed(1)}px), 5rem)`,
  };
}
