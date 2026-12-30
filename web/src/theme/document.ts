import type { Theme } from "./themes";

/** How a theme is shared: as one JSON object with these fields and no others. */
const format = "plotgres-theme";
const version = 1;
const fields = ["format", "version", "name", "accent", "ground", "rail", "contrast"] as const;
type Field = (typeof fields)[number];

/** The most bytes of a file. The server has the same limit. */
export const maxDocumentSize = 4 * 1024;
export const maxNameLength = 60;

/** What the server gets when a theme is saved, and what a file has. */
export const toDocument = ({ name, accent, ground, rail, contrast }: Theme) => ({
  format,
  version,
  name,
  accent,
  ground,
  rail,
  contrast,
});
export const writeDocument = (theme: Theme) => `${JSON.stringify(toDocument(theme), null, 2)}\n`;

export const isColor = (value: unknown): value is string =>
  typeof value === "string" && /^#[0-9a-f]{6}$/i.test(value) && value.length === 7;

/** Letters and symbols that nobody can see. The server has the same list. */
const looksEmpty = "\u115f\u1160\u2800\u3164\uffa0";

/** What is wrong with a text as the name of a theme. */
export function nameProblem(name: string): string | undefined {
  if (/\p{Cc}/u.test(name)) {
    return "The name must be one line of text.";
  }
  if (
    name !== "" &&
    !Array.from(name).some((character) => /[\p{L}\p{N}\p{P}\p{S}]/u.test(character) && !looksEmpty.includes(character))
  ) {
    return "The name must have a character that can be seen.";
  }
  const { length } = Array.from(name);
  // Half of a character, which no database can store.
  return length === 0 || length > maxNameLength || /\p{Cs}/u.test(name)
    ? `The name must have 1 to ${String(maxNameLength)} characters.`
    : undefined;
}

/** Why a text is no theme. `code` is that of the server for the same. */
export class DocumentError extends Error {
  readonly code: string;
  constructor(code: string, message: string) {
    super(message);
    this.code = code;
  }
}

const refuse = (field: Field, message: string) =>
  new DocumentError(`invalid_${field}`, `The field “${field}” ${message}`);
const noTheme = () => new DocumentError("invalid_theme", "This is not a theme. A theme is one JSON object.");

/**
 * Reads a theme that somebody else can have written. It accepts nothing but the fields that it knows, and names the
 * first one that is wrong. The server checks the same again, see internal/themes, and both read documentCases.json.
 */
export function readDocument(text: string): Theme {
  if (new TextEncoder().encode(text).length > maxDocumentSize) {
    throw new DocumentError("body_too_large", "This is too large for a theme. One has at most 4 KB.");
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw noTheme();
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    throw noTheme();
  }
  const values = new Map<string, unknown>(Object.entries(parsed));
  for (const name of values.keys()) {
    if (!(fields as readonly string[]).includes(name)) {
      throw new DocumentError(
        "unknown_field",
        `A theme has no field “${name.length > 40 ? `${name.slice(0, 40)}…` : name}”.`,
      );
    }
  }
  // JSON.parse takes the last one of two, which is not what somebody sees who reads the beginning.
  if (
    [...text.matchAll(/"(?:[^"\\]|\\.)*"(?=\s*:)/g)].length > values.size &&
    [...values.values()].every((value) => typeof value !== "object")
  ) {
    throw new DocumentError("duplicate_field", "A field is there twice.");
  }
  for (const field of fields) {
    if (!values.has(field)) {
      throw refuse(field, "is missing.");
    }
  }
  if (values.get("format") !== format) {
    throw refuse("format", `must be “${format}”.`);
  }
  if (values.get("version") !== version) {
    throw refuse("version", `must be ${String(version)}. Another one may need a newer Plotgres.`);
  }
  const name = values.get("name");
  if (typeof name !== "string") {
    throw refuse("name", "must be a text.");
  }
  const problem = nameProblem(name.trim());
  if (problem !== undefined) {
    throw new DocumentError("invalid_name", problem);
  }
  const colorOf = (field: "accent" | "ground" | "rail") => {
    const value = values.get(field);
    if (!isColor(value)) {
      throw refuse(field, "must be a colour like “#a8d1f7”.");
    }
    return value.toLowerCase();
  };
  const [accent, ground, rail] = [colorOf("accent"), colorOf("ground"), colorOf("rail")];
  const contrast = values.get("contrast");
  if (contrast !== "normal" && contrast !== "high") {
    throw refuse("contrast", "must be “normal” or “high”.");
  }
  return { name: name.trim(), accent, ground, rail, contrast };
}
