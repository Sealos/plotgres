import { inflateSync } from "node:zlib";

// Reads the texts of a PDF that Chromium made. It knows only what Chromium writes, which is a small part of the format.

export interface PdfPage {
  /** In points, of which an inch has 72. */
  width: number;
  height: number;
  /** All texts in the order in which they are drawn, without white space: a PDF has places of letters, and not always spaces. */
  text: string;
}

/** The form in which texts are compared. Some fonts have one glyph for two letters, and then the PDF can name the other one. */
export const squeezed = (text: string) => text.replace(/\s+/g, "").normalize("NFKC").replaceAll("\u0138", "\u043a");

interface Entry {
  dictionary: string;
  stream: Buffer | undefined;
}

function entriesOf(file: Buffer): Map<string, Entry> {
  const text = file.toString("latin1");
  const entries = new Map<string, Entry>();
  for (const match of text.matchAll(/(?:^|[\r\n])(\d+) 0 obj\s/g)) {
    const start = match.index + match[0].length;
    const end = text.indexOf("endobj", start);
    const at = text.indexOf("stream", start);
    if (at < 0 || at > end) {
      entries.set(match[1] ?? "", { dictionary: text.slice(start, end), stream: undefined });
      continue;
    }
    const dictionary = text.slice(start, at);
    const from = at + (text.startsWith("\r\n", at + 6) ? 8 : 7);
    const length = Number(/\/Length (\d+)(?! 0 R)/.exec(dictionary)?.[1] ?? 0);
    const data = file.subarray(from, from + length);
    entries.set(match[1] ?? "", { dictionary, stream: dictionary.includes("/FlateDecode") ? inflateSync(data) : data });
  }
  return entries;
}

/** The letters of a font by the numbers of its glyphs. */
function lettersOf(entry: Entry | undefined): Map<string, string> {
  const letters = new Map<string, string>();
  const read = (hex: string) => Buffer.from(hex, "hex").swap16().toString("utf16le");
  const text = entry?.stream?.toString("latin1") ?? "";
  for (const [, part = ""] of text.matchAll(/beginbfchar([^]*?)endbfchar/g)) {
    for (const [, glyph = "", letter = ""] of part.matchAll(/<(\w+)>\s*<(\w+)>/g)) {
      letters.set(glyph.toUpperCase(), read(letter));
    }
  }
  for (const [, part = ""] of text.matchAll(/beginbfrange([^]*?)endbfrange/g)) {
    for (const [, from = "", to = "", first = ""] of part.matchAll(/<(\w+)>\s*<(\w+)>\s*<(\w+)>/g)) {
      for (let glyph = parseInt(from, 16); glyph <= parseInt(to, 16); glyph++) {
        const last = (parseInt(first.slice(-4), 16) + glyph - parseInt(from, 16)).toString(16).padStart(4, "0");
        letters.set(glyph.toString(16).toUpperCase().padStart(from.length, "0"), read(first.slice(0, -4) + last));
      }
    }
  }
  return letters;
}

/** The pages of a PDF. */
export function readPdf(file: Buffer): PdfPage[] {
  const entries = entriesOf(file);
  const follow = (text: string, name: string) => {
    const number = new RegExp(`/${name} (\\d+) 0 R`).exec(text)?.[1];
    return number === undefined ? undefined : entries.get(number);
  };
  const textOf = (resources: string, content: Buffer | undefined): string => {
    const fonts = new Map<string, Map<string, string>>();
    let letters = new Map<string, string>();
    let text = "";
    for (const [, font, form, shown] of (content?.toString("latin1") ?? "").matchAll(
      /\/(\w+) [\d.-]+ Tf|\/(\w+) Do|(\[[^\]]*\]\s*TJ|<\w+>\s*Tj)/g,
    )) {
      if (font !== undefined) {
        letters = fonts.get(font) ?? lettersOf(follow(follow(resources, font)?.dictionary ?? "", "ToUnicode"));
        fonts.set(font, letters);
      } else if (form !== undefined) {
        const inner = follow(resources, form);
        text += inner?.dictionary.includes("/Form") === true ? textOf(inner.dictionary, inner.stream) : "";
      } else {
        for (const [, glyphs = ""] of (shown ?? "").matchAll(/<(\w+)>/g)) {
          // Some fonts have one byte for each glyph, and others two.
          const size = letters.keys().next().value?.length ?? 4;
          for (let at = 0; at < glyphs.length; at += size) {
            text += letters.get(glyphs.slice(at, at + size).toUpperCase()) ?? "";
          }
        }
      }
    }
    return text;
  };
  const pages = [...entries.values()].filter(({ dictionary }) => /\/Type\s*\/Page\b(?!s)/.test(dictionary));
  return pages.map(({ dictionary }) => {
    const [, width = "", height = ""] = /\/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]/.exec(dictionary) ?? [];
    return {
      width: Number(width),
      height: Number(height),
      text: squeezed(textOf(dictionary, follow(dictionary, "Contents")?.stream)),
    };
  });
}
