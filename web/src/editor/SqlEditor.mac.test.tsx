import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { SqlEditor } from "./SqlEditor";

// The editor looks at the platform once, when it is loaded.
vi.hoisted(() => {
  Object.defineProperty(navigator, "platform", { value: "MacIntel" });
});

const text = (content: HTMLElement) =>
  [...content.querySelectorAll(".cm-line")].map((line) => line.textContent).join("\n");

it.each([
  ["a US keyboard", "Ï"],
  ["a German keyboard", "Ì"],
  ["a keyboard where it is a dead key", "Dead"],
])("formats with Shift, Option and F on a Mac with %s", async (_, key) => {
  render(<SqlEditor label="Query" value="select a,b" onChange={vi.fn()} />);
  const content = await screen.findByRole("textbox", { name: "Query" });
  // Option changes the character of the key, which is typed unless the event is prevented.
  expect(fireEvent.keyDown(content, { key, code: "KeyF", ["keyCode"]: 70, shiftKey: true, altKey: true })).toBe(false);
  await waitFor(() => {
    expect(text(content)).toBe("select\n  a,\n  b");
  });
});

it("leaves other characters that Option types alone", async () => {
  render(<SqlEditor label="Query" value="select a,b" onChange={vi.fn()} />);
  const content = await screen.findByRole("textbox", { name: "Query" });
  expect(fireEvent.keyDown(content, { key: "ƒ", code: "KeyF", ["keyCode"]: 70, altKey: true })).toBe(true);
  expect(fireEvent.keyDown(content, { key: "Î", code: "KeyD", ["keyCode"]: 68, shiftKey: true, altKey: true })).toBe(
    true,
  );
});
