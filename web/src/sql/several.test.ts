import { describe, expect, it } from "vitest";

import { problemWith, resolveParameters } from "./parameters";
import { fromSentValue, fromSeveral, readList, sameSentValue, toSentValue, toSeveral, writeList } from "./several";

describe("several values", () => {
  it.each([[[]], [["a"]], [["a", "b,c", '"', "[", ""]]])("become a text and back: %j", (values) => {
    expect(readList(writeList(values))).toEqual(values);
  });

  it("take a text that is no list for one value", () => {
    expect(["Rome", "[Rome", "[1]", '{"a": 1}'].map(readList)).toEqual([["Rome"], ["[Rome"], ["[1]"], ['{"a": 1}']]);
  });

  it("are a list for the API only where there can be several", () => {
    expect(toSentValue('["a","b"]', true)).toEqual(["a", "b"]);
    expect(toSentValue('["a","b"]', undefined)).toBe('["a","b"]');
    expect(toSentValue("", true)).toBeNull();
    expect(fromSentValue("a", true)).toBe('["a"]');
    expect(fromSentValue(["a", "b"], undefined)).toBe("a");
    expect(sameSentValue(["a"], ["a"])).toBe(true);
    expect(sameSentValue(["a"], "a")).toBe(false);
  });

  it("have a default of their own in the API", () => {
    const sent = { default_value: null, multiple: true, default_values: ["a", "b"] };
    expect(fromSeveral(toSeveral(sent))).toEqual(sent);
    expect(fromSeveral({ defaultValue: null, multiple: true })).toEqual({ default_value: null, multiple: true });
    expect(fromSeveral(toSeveral({ default_value: "a" }))).toEqual({ default_value: "a" });
  });

  it("are checked one by one", () => {
    const numbers = { type: "integer", multiple: true } as const;
    expect(problemWith(numbers, writeList(["1", "2"]))).toBeUndefined();
    expect(problemWith(numbers, writeList(["1", "x"]))).toBe("x: Enter a whole number.");
    expect(problemWith(numbers, writeList(Array.from({ length: 1001 }, (_, index) => String(index))))).toMatch(
      /at most 1,000/,
    );
    expect(
      resolveParameters([{ name: "n", label: "", ...numbers, defaultValue: '["3"]', required: true }], {}),
    ).toEqual({ ok: true, values: { n: ["3"] } });
  });
});
