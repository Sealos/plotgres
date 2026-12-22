import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { OptionList, type PickerGroup } from "./Picker";

const groups: readonly PickerGroup[] = [
  { label: "public", options: [{ key: "o", label: "orders", description: "The products are elsewhere" }, { key: "l", label: "old_products" }] },
  { label: "stock", options: [{ key: "p", label: "products" }] },
];

function open(props: { groups?: readonly PickerGroup[]; selected?: ReadonlySet<string> } = {}) {
  const onChoose = vi.fn();
  render(<OptionList label="Search" groups={groups} empty="Nothing" autoFocus onChoose={onChoose} {...props} />);
  const search = screen.getByRole("combobox");
  return { onChoose, search, type: (value: string) => { fireEvent.change(search, { target: { value } }); }, press: (key: string) => fireEvent.keyDown(search, { key }) };
}
const active = () => document.getElementById(screen.getByRole("combobox").getAttribute("aria-activedescendant") ?? "")?.textContent;

it("chooses the best name first, also if another group has a description with the words", () => {
  const { onChoose, type, press } = open();
  type("products");
  expect(screen.getAllByRole("option").map(({ textContent }) => textContent)).toEqual(["old_products", "ordersThe products are elsewhere", "products"]);
  expect(active()).toBe("products");
  press("Enter");
  expect(onChoose).toHaveBeenCalledWith("p");
});

it("moves around with the arrows, and leaves other keys to the search", () => {
  const { onChoose, press } = open();
  expect(active()).toContain("orders");
  press("ArrowUp");
  expect(active()).toBe("products");
  press("ArrowDown");
  press("ArrowDown");
  expect(active()).toBe("old_products");
  expect(press("a")).toBe(true);
  expect(onChoose).not.toHaveBeenCalled();
});

it("says what is chosen, what was not found and that there is more", () => {
  const { type } = open({ selected: new Set(["l"]) });
  expect(screen.getAllByRole("option", { selected: true })).toHaveLength(1);
  type("xyz");
  expect(screen.getByRole("status").textContent).toContain("xyz");
});

it("draws only as many as somebody can read", () => {
  open({ groups: [{ label: "public", options: Array.from({ length: 5000 }, (_, index) => ({ key: String(index), label: `t${String(index)}` })) }] });
  expect(screen.getAllByRole("option")).toHaveLength(200);
  expect(screen.getByText("4,800 more. Search to find them.")).toBeDefined();
});
