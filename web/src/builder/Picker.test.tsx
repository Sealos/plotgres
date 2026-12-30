import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { PublicStatus } from "../schema/publicTables";
import { OptionList, type PickerGroup } from "./Picker";

const groups: readonly PickerGroup[] = [
  {
    label: "public",
    options: [
      { key: "o", label: "orders", description: "The products are elsewhere" },
      { key: "l", label: "old_products" },
    ],
  },
  { label: "stock", options: [{ key: "p", label: "products" }] },
];

function open(props: { groups?: readonly PickerGroup[]; selected?: ReadonlySet<string> } = {}) {
  const onChoose = vi.fn();
  render(<OptionList label="Search" groups={groups} empty="Nothing" autoFocus onChoose={onChoose} {...props} />);
  const search = screen.getByRole("combobox");
  return {
    onChoose,
    search,
    type: (value: string) => {
      fireEvent.change(search, { target: { value } });
    },
    press: (key: string) => fireEvent.keyDown(search, { key }),
  };
}
const active = () =>
  document.getElementById(screen.getByRole("combobox").getAttribute("aria-activedescendant") ?? "")?.textContent;

it("chooses the best name first, also if another group has a description with the words", () => {
  const { onChoose, type, press } = open();
  type("products");
  expect(screen.getAllByRole("option").map(({ textContent }) => textContent)).toEqual([
    "old_products",
    "ordersThe products are elsewhere",
    "products",
  ]);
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
  open({
    groups: [
      {
        label: "public",
        options: Array.from({ length: 5000 }, (_, index) => ({ key: String(index), label: `t${String(index)}` })),
      },
    ],
  });
  expect(screen.getAllByRole("option")).toHaveLength(200);
  expect(screen.getByText("4,800 more. Search to find them.")).toBeDefined();
});

it("waits for what is still loaded, and says so instead of that nothing was found", () => {
  const onChoose = vi.fn();
  const list = (all: readonly PickerGroup[]) => (
    <OptionList label="Search" groups={all} empty="Loading the tables" onChoose={onChoose} />
  );
  const { rerender } = render(list([]));
  const search = screen.getByRole("combobox");
  const type = (value: string) => {
    fireEvent.change(search, { target: { value } });
  };
  type("products");
  expect(screen.getByRole("status").textContent).toBe("Loading the tables");
  fireEvent.keyDown(search, { key: "Enter" });
  rerender(list(groups));
  expect(onChoose.mock.calls).toEqual([["p"]]);
  rerender(list([]));
  // Who types on did not mean what was there before.
  fireEvent.keyDown(search, { key: "Enter" });
  type("orders");
  rerender(list(groups));
  expect(onChoose).toHaveBeenCalledTimes(1);
});

it("says so while it is not known which tables are public", () => {
  const list = (publicStatus: PublicStatus) => (
    <OptionList
      label="Search"
      groups={[{ label: "public", options: [{ key: "o", label: "orders", publicStatus }] }]}
      empty="Nothing"
      onChoose={vi.fn()}
    />
  );
  const { rerender } = render(list("unknown"));
  expect(screen.getByText("Looking for tables that public links use.")).toBeDefined();
  rerender(list("no"));
  expect(screen.queryByText("Looking for tables that public links use.")).toBeNull();
});
