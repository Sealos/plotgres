/**
 * The part of Markdown that texts on dashboards can have: headings, lists, bold, italic, code and links. This returns what
 * to show, and FormattedText makes elements of it. There is no HTML anywhere. internal/richtext has the same rules for
 * reports, and the tests of both read cases.json.
 */
export interface Block {
  kind: "heading" | "paragraph" | "bullets" | "numbers";
  /** Of a heading, from 1 to 3. */
  level?: number;
  /** The first number of a list with numbers. */
  start?: number;
  /** The items of a list. Everything else has one. A line can have line breaks. */
  lines: readonly (readonly Span[])[];
}

/** A piece of a line that looks the same everywhere. */
export interface Span {
  text: string;
  bold?: true;
  italic?: true;
  code?: true;
  /** An address that isAddress accepts. */
  link?: string;
}

type Style = Omit<Span, "text">;

const trim = (line: string) => line.replace(/^[ \t]+|[ \t]+$/g, "");

/** Reads a text. What it does not know stays as it was written. */
export function parse(text: string): readonly Block[] {
  const blocks: (Omit<Block, "lines"> & { lines: string[] })[] = [];
  /** Whether the next line can belong to the last block. */
  let isOpen = false;
  const goesOn = () => isOpen;
  const begin = (block: Omit<Block, "lines">, line: string) => {
    blocks.push({ ...block, lines: [line] });
    isOpen = true;
  };
  const item = (block: Omit<Block, "lines">, line: string) => {
    const last = blocks.at(-1);
    if (isOpen && last?.kind === block.kind) {
      last.lines.push(line);
    } else {
      begin(block, line);
    }
  };
  for (const whole of text.replaceAll("\r\n", "\n").split("\n")) {
    const line = trim(whole);
    if (line === "") {
      isOpen = false;
      continue;
    }
    const heading = /^(#{1,6})[ \t]+(.+)$/s.exec(line);
    if (heading !== null) {
      begin({ kind: "heading", level: Math.min(heading[1]?.length ?? 1, 3) }, heading[2] ?? "");
      isOpen = false;
      continue;
    }
    const bullet = /^[-*][ \t]+(.+)$/s.exec(line);
    if (bullet !== null) {
      item({ kind: "bullets" }, bullet[1] ?? "");
      continue;
    }
    // Not more digits, so that a line which begins with a year is no list.
    const number = /^([0-9]{1,3})\.[ \t]+(.+)$/s.exec(line);
    if (number !== null) {
      item({ kind: "numbers", start: Number(number[1]) }, number[2] ?? "");
      continue;
    }
    const last = blocks.at(-1);
    // A line below an item belongs to it if it is indented.
    if (goesOn() && last !== undefined && (last.kind === "paragraph" || /^(?: {2}|\t)/.test(whole))) {
      last.lines.push(`${last.lines.pop() ?? ""}\n${line}`);
    } else {
      begin({ kind: "paragraph" }, line);
    }
  }
  return blocks.map((block) => ({ ...block, lines: block.lines.map((line) => spansOf(line, {})) }));
}

const isEscape = (s: string, i: number) => s[i] === "\\" && /^[!-/:-@[-`{-~]$/.test(s[i + 1] ?? "");
const isSpace = (character: string | undefined) => character === " " || character === "\t" || character === "\n";

/** How many stars there are from i on. */
function runOf(s: string, i: number): number {
  let count = 0;
  while (s[i + count] === "*") {
    count++;
  }
  return count;
}

/** Reads what is inside of a line. Bold is never inside of bold, and so on, so this goes at most three levels deep. */
function spansOf(s: string, style: Style): Span[] {
  const found: Span[] = [];
  let text = "";
  // Once one of these has no end, those after it have none either. So a long text of beginnings is read fast.
  const missing = { code: false, bold: false, italic: false };
  const flush = () => {
    if (text !== "") {
      found.push({ text, ...style });
      text = "";
    }
  };
  for (let i = 0; i < s.length;) {
    if (isEscape(s, i)) {
      text += s[i + 1] ?? "";
      i += 2;
      continue;
    }
    if (s[i] === "`" && !missing.code) {
      const end = s.indexOf("`", i + 1);
      if (end < 0) {
        missing.code = true;
      } else if (end > i + 1) {
        flush();
        found.push({ text: s.slice(i + 1, end), ...style, code: true });
        i = end + 1;
        continue;
      }
    } else if (s[i] === "[" && style.link === undefined) {
      const link = linkAt(s, i);
      if (link !== undefined) {
        flush();
        found.push(...spansOf(link.label, { ...style, link: link.address }));
        i = link.end;
        continue;
      }
    } else if (s[i] === "*") {
      const count = runOf(s, i);
      const next = s[i + count];
      if (next !== undefined && !isSpace(next)) {
        const kind =
          (count === 2 || count === 3) && style.bold !== true
            ? "bold"
            : count === 1 && style.italic !== true
              ? "italic"
              : undefined;
        if (kind !== undefined && !missing[kind]) {
          const size = kind === "bold" ? 2 : 1;
          const end = endOf(s, i + count, size);
          if (end < 0) {
            missing[kind] = true;
          } else {
            flush();
            found.push(...spansOf(s.slice(i + size, end), { ...style, [kind]: true }));
            i = end + size;
            continue;
          }
        }
      }
      text += "*".repeat(count);
      i += count;
      continue;
    }
    text += s[i] ?? "";
    i++;
  }
  flush();
  return found;
}

/** The end of what is between stars, or -1. Of three stars, the last ones end what began first. */
function endOf(s: string, from: number, size: 1 | 2): number {
  let i = from;
  while (i < s.length) {
    if (isEscape(s, i)) {
      i += 2;
      continue;
    }
    if (s[i] === "`") {
      const end = s.indexOf("`", i + 1);
      if (end > i + 1) {
        i = end + 1;
        continue;
      }
    }
    if (s[i] !== "*") {
      i++;
      continue;
    }
    const count = runOf(s, i);
    if ((count === size || count === 3) && !isSpace(s[i - 1])) {
      return i + count - size;
    }
    i += count;
  }
  return -1;
}

/** Reads [label](address). */
function linkAt(s: string, start: number): { label: string; address: string; end: number } | undefined {
  let close = start + 1;
  while (close < s.length && s[close] !== "]") {
    if (s[close] === "[") {
      return undefined;
    }
    close += isEscape(s, close) ? 2 : 1;
  }
  if (close <= start + 1 || s[close + 1] !== "(") {
    return undefined;
  }
  let depth = 0;
  for (let i = close + 2; i < s.length && !isSpace(s[i]); i++) {
    if (s[i] === "(") {
      depth++;
    } else if (s[i] === ")" && depth > 0) {
      depth--;
    } else if (s[i] === ")") {
      const address = s.slice(close + 2, i);
      return isAddress(address) ? { label: s.slice(start + 1, close), address, end: i + 1 } : undefined;
    }
  }
  return undefined;
}

/**
 * Whether a link can lead there: to the web, to an email address, or to a page of Plotgres, which begins with one slash. A
 * second slash would begin the name of another host, and so would an @ hide one.
 */
export const isAddress = (address: string): boolean =>
  !/[\x00-\x20\x7f\\<>"`]/.test(address) &&
  (/^https?:\/\/[^/?#@]+(?:[/?#][^]*)?$/i.test(address) ||
    /^mailto:[^@?]+@[^@?]+(?:\?[^]*)?$/i.test(address) ||
    /^\/(?:[^/][^]*)?$/.test(address));
