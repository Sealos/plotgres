import { expect, it } from "vitest";

import { formatJson } from "./formatJson";

it("indents without changing numbers", () => {
  expect(formatJson('{"id": 12345678901234567890, "price": 1.50, "e": [1E400, -0]}')).toBe(
    '{\n  "id": 12345678901234567890,\n  "price": 1.50,\n  "e": [\n    1E400,\n    -0\n  ]\n}',
  );
});

it("leaves the content of strings alone", () => {
  const text = '{"a,b": "{\\"x\\": [1, 2]}", "c": "\\\\"}';
  expect(formatJson(text)).toBe('{\n  "a,b": "{\\"x\\": [1, 2]}",\n  "c": "\\\\"\n}');
});

it("keeps empty objects and arrays on one line", () => {
  expect(formatJson('{"a": {}, "b": [ ]}')).toBe('{\n  "a": {},\n  "b": []\n}');
  expect(formatJson("null")).toBe("null");
});

it("leaves very long values as they are", () => {
  expect(formatJson(`"${"a".repeat(10_000_000)}"`)).toBeUndefined();
  expect(formatJson(`["${"a".repeat(900_000)}"]`)).toContain("\n");
});

it("leaves deeply nested values as they are, because indentation would grow without end", () => {
  const text = "[".repeat(6000) + "]".repeat(6000);
  expect(formatJson(`[${text}]`)).toBeUndefined();
});

it("does not pretend that other text is JSON", () => {
  expect(formatJson('{"cut": "of')).toBeUndefined();
});
