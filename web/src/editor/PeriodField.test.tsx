import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { PeriodField } from "./PeriodField";

function open(props: Partial<Parameters<typeof PeriodField>[0]> = {}) {
  const onChange = vi.fn();
  const onSubmit = vi.fn((event: React.SyntheticEvent) => {
    event.preventDefault();
  });
  render(
    <form onSubmit={onSubmit}>
      <PeriodField name="p" label="Ordered" value="" onChange={onChange} {...props} />
    </form>,
  );
  const button = screen.getByRole("button", { name: /^Ordered: / });
  fireEvent.click(button);
  return { onChange, onSubmit, button, dialog: within(screen.getByRole("dialog", { name: "Ordered" })) };
}

it("says its value in words, and chooses one of the usual periods", () => {
  const { onChange, button, dialog } = open({ value: "last-7-days", hint: "16 Dec 2026 to 22 Dec 2026" });
  expect(button.textContent).toBe("Last 7 days");
  expect(button.getAttribute("aria-expanded")).toBe("true");
  expect(document.getElementById(button.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
    "16 Dec 2026 to 22 Dec 2026",
  );
  const chosen = dialog.getByRole("button", { name: "Last 7 days" });
  expect(chosen.getAttribute("aria-pressed")).toBe("true");
  expect(document.activeElement).toBe(chosen);
  fireEvent.click(dialog.getByRole("button", { name: "Last month" }));
  expect(onChange).toHaveBeenCalledWith("last-month");
  expect(screen.queryByRole("dialog", { name: "Ordered" })).toBeNull();
});

it("takes any number of days or months, with or without the present one", () => {
  const { onChange, onSubmit, dialog } = open();
  const count = dialog.getByRole("textbox", { name: "Last" });
  fireEvent.change(count, { target: { value: "0" } });
  fireEvent.keyDown(count, { key: "Enter" });
  expect(dialog.getByText("From 1 to 9999.")).toBeDefined();
  fireEvent.change(count, { target: { value: "3" } });
  fireEvent.change(dialog.getByRole("combobox", { name: "Unit" }), { target: { value: "month" } });
  fireEvent.click(dialog.getByRole("checkbox", { name: "Include this month" }));
  fireEvent.keyDown(count, { key: "Enter" });
  expect(onChange.mock.calls).toEqual([["last-3-months-including-current"]]);
  expect(onSubmit).not.toHaveBeenCalled();
});

it("takes two days, of which one can be open", () => {
  const { onChange, dialog } = open({ value: "2026-01-01..2026-01-31" });
  const [from, to] = [dialog.getByLabelText<HTMLInputElement>("From"), dialog.getByLabelText<HTMLInputElement>(/^To/)];
  expect([from.value, to.value]).toEqual(["2026-01-01", "2026-01-31"]);
  const use = dialog.getAllByRole("button", { name: "Use" })[1];
  if (use === undefined) {
    throw new Error("There is no button for the days");
  }
  fireEvent.change(from, { target: { value: "2026-02-01" } });
  fireEvent.click(use);
  expect(dialog.getByText("The last day is before the first.")).toBeDefined();
  fireEvent.change(to, { target: { value: "" } });
  fireEvent.click(use);
  expect(onChange.mock.calls).toEqual([["2026-02-01.."]]);
});

it("goes back to its default, or to no value", () => {
  const { onChange, dialog } = open({ value: "today", fallback: "last-week" });
  fireEvent.click(dialog.getByRole("button", { name: "Default: Last week" }));
  expect(onChange).toHaveBeenCalledWith("");
});

it("shows its default, and what is wrong", () => {
  render(
    <PeriodField name="p" label="Ordered" value="" fallback="last-week" error="Choose a period." onChange={vi.fn()} />,
  );
  const button = screen.getByRole("button", { name: "Ordered: Last week" });
  expect(document.getElementById(button.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Choose a period.");
});
