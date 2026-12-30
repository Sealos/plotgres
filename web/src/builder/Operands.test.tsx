import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { Operands } from "./Operands";

afterEach(() => {
  vi.useRealTimers();
});

/** Shows the values of a column with a date and a time, and what they are after each change. */
function open(start: readonly string[], count: "one" | "two" = "one") {
  const seen = { operands: start };
  const Shown = () => {
    const [operands, setOperands] = useState(start);
    return (
      <Operands
        name="at"
        category="timestamp"
        values={[]}
        count={count}
        operands={operands}
        onChange={(next) => {
          seen.operands = next;
          setOperands(next);
        }}
      />
    );
  };
  render(<Shown />);
  return seen;
}
const field = (label = "Value") => screen.getByLabelText<HTMLInputElement>(label);
const enter = (value: string, label?: string) => {
  fireEvent.change(field(label), { target: { value } });
};
const withTime = () => screen.getByRole<HTMLInputElement>("checkbox", { name: "With the time of day" });

it("keeps asking for the time when a value is cleared", () => {
  const seen = open(["2026-01-31T10:00"]);
  enter("");
  expect(seen.operands).toEqual([]);
  expect([field().type, withTime().checked]).toEqual(["datetime-local", true]);
  enter("2026-02-01T08:30");
  expect(seen.operands).toEqual(["2026-02-01T08:30"]);
  fireEvent.click(withTime());
  expect(seen.operands).toEqual(["2026-02-01"]);
  expect(field().type).toBe("date");
  // Without a value, the filter goes on waiting for one.
  fireEvent.click(withTime());
  enter("");
  fireEvent.click(withTime());
  expect(seen.operands).toEqual([]);
});

it("shows every value that the server accepts, also what a field for times cannot", () => {
  for (const value of ["2026-01-31T10:00:00Z", "2026-01-31 10:00+02", "2026-01-31T10:00:00.123456"]) {
    open([value]);
    expect([field().value, withTime().checked]).toEqual([value, true]);
    document.body.innerHTML = "";
  }
  open(["2026-01-31 10:00"]);
  expect([field().type, field().value]).toEqual(["datetime-local", "2026-01-31T10:00"]);
});

it("shows a time that a field for times cannot", () => {
  for (const [value, type] of [
    ["08:30", "time"],
    ["08:30:15", "time"],
    ["08:30+02", "text"],
    ["24:00", "text"],
    ["8:30", "text"],
    ["", "time"],
  ] as const) {
    const { unmount } = render(
      <Operands name="at" category="time" values={[]} count="one" operands={[value]} onChange={vi.fn()} />,
    );
    expect([field().type, field().value]).toEqual([type, value]);
    unmount();
  }
});

it("shows a day and a moment beside each other", () => {
  open(["2026-01-31T10:00", "2026-02-01"], "two");
  expect([field("From").type, field("To").type, field("To").value]).toEqual(["datetime-local", "date", "2026-02-01"]);
});

it("starts with the day of the person, which can be another one than in UTC", () => {
  vi.useFakeTimers();
  const evening = new Date(2026, 0, 31, 23, 30);
  const morning = new Date(2026, 0, 31, 0, 30);
  for (const now of [evening, morning]) {
    vi.setSystemTime(now);
    const seen = open([]);
    fireEvent.click(withTime());
    expect(seen.operands).toEqual(["2026-01-31T00:00"]);
    document.body.innerHTML = "";
  }
});

it.each(["enum", "text", "number"] as const)("offers the known values of a column of the type %s", (category) => {
  const onChange = vi.fn();
  const { rerender } = render(
    <Operands
      name="status"
      category={category}
      values={["2", "1"]}
      count="many"
      operands={["1", "7"]}
      onChange={onChange}
    />,
  );
  // One that is not allowed any more can be taken away.
  expect(
    screen
      .getAllByRole("checkbox")
      .map((box) => [(box as HTMLInputElement).labels?.[0]?.textContent, (box as HTMLInputElement).checked]),
  ).toEqual([
    ["7", true],
    ["2", false],
    ["1", true],
  ]);
  fireEvent.click(screen.getByRole("checkbox", { name: "2" }));
  expect(onChange).toHaveBeenLastCalledWith(["7", "2", "1"]);
  rerender(
    <Operands name="status" category={category} values={["2", "1"]} count="one" operands={["1"]} onChange={onChange} />,
  );
  expect(screen.getAllByRole("option").map(({ textContent }) => textContent)).toEqual(["2", "1"]);
  fireEvent.change(field(), { target: { value: "2" } });
  expect(onChange).toHaveBeenLastCalledWith(["2"]);
});

it("can ask for an empty text that a check allows", () => {
  const onChange = vi.fn();
  render(
    <Operands name="status" category="text" values={["", "new"]} count="many" operands={[]} onChange={onChange} />,
  );
  fireEvent.click(screen.getByRole("checkbox", { name: "(empty)" }));
  expect(onChange).toHaveBeenLastCalledWith([""]);
});
