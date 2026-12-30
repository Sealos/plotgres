import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import type { EventGroup } from "./events";
import { EventLines } from "./EventLines";

const placed = (name: string, when: string, description = "") => ({
  at: 0,
  when,
  event: { name, description, day: "2026-03-12" },
});
const groups: EventGroup[] = [
  { left: 20, events: [placed("Release <b>2.0</b>", "12 Mar 2026", "The new shop")] },
  { left: 80, events: [placed("New price", "1 Apr 2026"), placed("Campaign", "2 Apr 2026")] },
  { left: 140, events: Array.from({ length: 20 }, (_, index) => placed(`Event ${String(index)}`, "1 May 2026")) },
];

it("names all events of a line, and never takes a name for HTML", () => {
  render(<EventLines groups={groups} area={{ top: 26, bottom: 200 }} />);
  const marks = screen.getAllByRole("button");
  expect(marks.slice(0, 2).map((mark) => mark.getAttribute("aria-label"))).toEqual([
    "12 Mar 2026: Release <b>2.0</b>, The new shop",
    "1 Apr 2026: New price. 2 Apr 2026: Campaign",
  ]);
  // Of two events, the mark says how many.
  expect(marks.map((mark) => mark.textContent)).toEqual(["", "2", "20"]);
  expect(marks[2]?.getAttribute("aria-label")).toContain("Event 19");
  expect(screen.getByText("Release <b>2.0</b>")).toBeDefined();
  expect(screen.getByText("and 8 more")).toBeDefined();
});

it("is one stop of the Tab key, with the arrows between its lines", () => {
  render(<EventLines groups={groups} area={{ top: 26, bottom: 200 }} />);
  const bar = screen.getByRole("toolbar", { name: "Events" });
  const marks = screen.getAllByRole("button");
  const stops = () => marks.map((mark) => mark.tabIndex);
  expect(stops()).toEqual([0, -1, -1]);
  marks[0]?.focus();
  for (const [key, at] of [
    ["ArrowRight", 1],
    ["ArrowRight", 2],
    ["ArrowRight", 2],
    ["Home", 0],
    ["ArrowLeft", 0],
    ["End", 2],
  ] as const) {
    fireEvent.keyDown(document.activeElement ?? bar, { key });
    expect(document.activeElement).toBe(marks[at]);
  }
  expect(stops()).toEqual([-1, -1, 0]);
});
