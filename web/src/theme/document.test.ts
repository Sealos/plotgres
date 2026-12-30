import { describe, expect, it } from "vitest";

import { DocumentError, readDocument, writeDocument } from "./document";
import cases from "./documentCases.json";
import { readyThemes } from "./themes";

function read(text: string) {
  try {
    return { theme: readDocument(text) };
  } catch (error) {
    if (error instanceof DocumentError) {
      return { code: error.code, message: error.message };
    }
    throw error;
  }
}

describe("a theme as JSON", () => {
  // The server reads the same cases.
  it.each(cases)("is read or refused: $name", ({ text, theme, code }) => {
    const found = read(text);
    expect(found.theme).toEqual(theme);
    expect(found.code).toBe(code);
    const field =
      code?.startsWith("invalid_") === true && code !== "invalid_theme" ? code.slice("invalid_".length) : "";
    expect(found.message ?? "").toContain(field);
  });

  it("is the same after it was written and read", () => {
    for (const theme of [...Object.values(readyThemes), { ...readyThemes.fjord, name: '"accent": \\ </style> {}' }]) {
      expect(readDocument(writeDocument(theme))).toEqual(theme);
    }
  });

  it("has at most 4 KB", () => {
    expect(read(writeDocument({ ...readyThemes.fjord, name: "ä".repeat(2100) })).code).toBe("body_too_large");
    expect(read(`${writeDocument(readyThemes.fjord)}${" ".repeat(3500)}`).theme).toEqual(readyThemes.fjord);
  });
});
