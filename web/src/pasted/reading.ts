import type { ListColumn, Reading } from "./types";

/** As much as one request can have, with room for the rest of it. The server counts what is left more exactly. */
export const mostCharacters = 900_000;

/**
 * The text of a CSV file. Excel writes UTF-8, UTF-16 or, in much of Europe, Windows-1252. What is not valid UTF-8 is read as the last
 * one, in which every byte is a character: the preview shows whether that was right.
 */
export function textOfFile(bytes: Uint8Array): string {
  const [first, second] = bytes;
  if ((first === 0xff && second === 0xfe) || (first === 0xfe && second === 0xff)) {
    return new TextDecoder(first === 0xff ? "utf-16le" : "utf-16be").decode(bytes);
  }
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder("windows-1252").decode(bytes);
  }
}

/** A name for SQL that is made of another one, such as that of a file: small letters, digits and underscores. */
export function nameFrom(text: string): string {
  const plain = text
    .replace(/\.[a-z0-9]{1,5}$/i, "")
    .toLowerCase()
    .replaceAll("ß", "ss")
    .replaceAll("ø", "o")
    .replaceAll("æ", "ae")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "");
  return (/^\d/.test(plain) ? `_${plain}` : plain).slice(0, 50);
}

/** What is wrong with the name of a column. The server refuses the same, because the name gets into SQL. An empty one is found out. */
export const problemWithName = (name: string): string | undefined =>
  /['\\\u0000-\u001f\u007f-\u009f]/.test(name)
    ? `The name of the column ${name} cannot have an apostrophe, a backslash or a line break.`
    : undefined;

/** The types that a list had before, for the columns with the same names, so that a new version of it does not change them. */
export const typesLike = (columns: readonly ListColumn[], before: readonly ListColumn[]): readonly ListColumn[] =>
  columns.map((column) => ({ ...column, type: before.find(({ name }) => name === column.name)?.type ?? column.type }));

/** The columns that a list had and does not have any more. What uses them stops. */
export const lostColumns = (reading: Pick<Reading, "columns">, before: readonly ListColumn[]): readonly string[] =>
  before.map(({ name }) => name).filter((name) => !reading.columns.some((column) => column.name === name));
