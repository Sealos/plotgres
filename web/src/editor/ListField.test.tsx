import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Choice, ChoiceSource, FoundChoices } from "../sql/choices";
import { ListField } from "./ListField";

const countries: readonly Choice[] = [{ value: "DE", label: "Germany" }, { value: "FR", label: "France" }, { value: "IT", label: "Italy" }];

function sourceOf(choices: readonly Choice[], changes: { only?: boolean } = {}) {
  const load = vi.fn(({ search, selected }: Parameters<ChoiceSource["load"]>[0]): Promise<FoundChoices> => Promise.resolve({
    choices: choices.filter(({ label }) => label.toLowerCase().includes(search.toLowerCase())),
    selected: choices.filter(({ value }) => selected.includes(value)),
    more: false,
  }));
  return { key: "1", hasLabels: true, only: false, ...changes, load };
}

async function open(props: Partial<Parameters<typeof ListField>[0]> = {}) {
  const onChange = vi.fn();
  const onSubmit = vi.fn((event: React.SyntheticEvent) => { event.preventDefault(); });
  render(<form onSubmit={onSubmit}><ListField name="c" label="Country" type="text" value="" multiple={false} onChange={onChange} {...props} /></form>);
  const button = screen.getByRole("button", { name: /^Country: / });
  fireEvent.click(button);
  const search = await screen.findByRole("combobox");
  await waitFor(() => { expect(screen.getByRole("listbox").getAttribute("aria-busy")).toBe("false"); });
  const names = () => within(screen.getByRole("listbox")).queryAllByRole("option").map((option) => option.textContent);
  /** The option that Enter would choose, as a screen reader hears it. */
  const active = () => document.getElementById(search.getAttribute("aria-activedescendant") ?? "")?.textContent;
  const type = (text: string) => { fireEvent.change(search, { target: { value: text } }); };
  const press = (key: string) => { fireEvent.keyDown(search, { key }); };
  return { onChange, onSubmit, button, search, names, active, type, press };
}

describe("one value from a list", () => {
  it("is chosen with the keyboard, by its label", async () => {
    const { onChange, onSubmit, search, names, active, press } = await open({ source: sourceOf(countries) });
    expect(document.activeElement).toBe(search);
    expect(names()).toEqual(["GermanyDE", "FranceFR", "ItalyIT"]);
    press("ArrowDown");
    expect(active()).toBe("FranceFR");
    press("ArrowUp");
    press("ArrowUp");
    expect(active()).toBe("ItalyIT");
    press("Enter");
    expect(onChange.mock.calls).toEqual([["IT"]]);
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  it("is searched for by the server, and can be another one if the list allows it", async () => {
    const source = sourceOf(countries);
    const { onChange, names, type } = await open({ source });
    type("fran");
    await waitFor(() => { expect(names()).toEqual(["FranceFR", "Use “fran”"]); });
    expect(source.load.mock.calls.map(([{ search }]) => search)).toEqual(["", "fran"]);
    fireEvent.click(screen.getByRole("option", { name: "Use “fran”" }));
    expect(onChange).toHaveBeenCalledWith("fran");
  });

  it("waits for the answer if Enter is pressed before it is there", async () => {
    const { onChange, type, press } = await open({ source: sourceOf(countries) });
    type("ital");
    press("Enter"); // The list still begins with Germany.
    expect(onChange).not.toHaveBeenCalled();
    await waitFor(() => { expect(onChange.mock.calls).toEqual([["IT"]]); });
  });

  it("is only one of the list if nothing else is allowed", async () => {
    const { names, type, press, onChange } = await open({ source: sourceOf(countries, { only: true }) });
    type("Spain");
    await screen.findByText("Nothing in the list has this.");
    expect(names()).toEqual([]);
    press("Enter");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("shows its label once that is known, and can be taken away", async () => {
    const { button, onChange } = await open({ source: sourceOf(countries), value: "IT" });
    await waitFor(() => { expect(button.textContent).toBe("Italy"); });
    expect(button.getAttribute("aria-label")).toBe("Country: Italy");
    fireEvent.click(screen.getByRole("button", { name: "Take the value away" }));
    expect(onChange).toHaveBeenCalledWith("");
  });

  it("says why the list is not there, and loads it again", async () => {
    let fails = true;
    const source = sourceOf(countries);
    const load = vi.fn((...request: Parameters<ChoiceSource["load"]>) => (fails ? Promise.reject(new Error("no")) : source.load(request[0])));
    const { names } = await open({ source: { ...source, load } });
    expect(screen.getByRole("status").getAttribute("data-problem")).toBe("true");
    fails = false;
    fireEvent.click(screen.getByRole("button", { name: "Load again" }));
    await waitFor(() => { expect(names()).toHaveLength(3); });
    expect(load.mock.lastCall?.[0]).toMatchObject({ refresh: true });
  });
});

describe("an exact match", () => {
  const numbers = ["15", "25", "5"].map((value) => ({ value, label: value }));

  it("comes first, so that Enter chooses it", async () => {
    const { onChange, names, type, press } = await open({ source: { ...sourceOf(numbers), hasLabels: false }, type: "integer" });
    type("5");
    await waitFor(() => { expect(names()).toEqual(["5", "15", "25"]); });
    press("Enter");
    await waitFor(() => { expect(onChange.mock.calls).toEqual([["5"]]); });
  });

  it("is no number that only has it inside", async () => {
    const { onChange, names, type, press } = await open({ source: { ...sourceOf(numbers.slice(0, 2)), hasLabels: false }, type: "integer" });
    type("5");
    await waitFor(() => { expect(names()).toEqual(["Use “5”", "15", "25"]); });
    press("Enter");
    expect(onChange.mock.calls).toEqual([["5"]]);
  });

  it("comes first by its label, and what was typed can be used all the same", async () => {
    const countries = [{ value: "JP", label: "Japan" }, { value: "7", label: "an" }];
    const { onChange, names, type } = await open({ source: sourceOf(countries) });
    type("an");
    await waitFor(() => { expect(names()).toEqual(["an7", "JapanJP", "Use “an”"]); });
    fireEvent.click(screen.getByRole("option", { name: "Use “an”" }));
    expect(onChange.mock.calls).toEqual([["an"]]);
  });

  it("is found although a long list does not show it", async () => {
    const source = sourceOf(numbers, { only: true });
    source.load.mockImplementation(({ search, selected }) => Promise.resolve({ choices: numbers.slice(0, search === "" ? 3 : 2), selected: numbers.filter(({ value }) => selected.includes(value)), more: true }));
    const { onChange, names, type, press } = await open({ source });
    type("5");
    await waitFor(() => { expect(names()).toEqual(["5", "15", "25"]); });
    press("Enter");
    await waitFor(() => { expect(onChange.mock.calls).toEqual([["5"]]); });
  });

  it("counts for the keys that run too", async () => {
    const { onChange, names, type, search } = await open({ source: sourceOf(countries) });
    type("Italy");
    await waitFor(() => { expect(names()[0]).toBe("ItalyIT"); });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    expect(onChange.mock.calls).toEqual([["IT"]]);
  });

  it("can be used if a list that allows nothing else is too long to know it", async () => {
    const source = sourceOf([], { only: true });
    source.load.mockImplementation(({ selected }) => Promise.resolve({ choices: [], selected: [], unchecked: selected, more: true }));
    const { onChange, names, type, press } = await open({ source, value: "9" });
    expect(await screen.findByText("It could not be checked whether the list has 9.")).toBeDefined();
    type("5");
    await waitFor(() => { expect(names()).toEqual(["Use “5”"]); });
    expect(screen.getByText("The list is too long to search all of it.")).toBeDefined();
    press("Enter");
    await waitFor(() => { expect(onChange.mock.calls).toEqual([["5"]]); });
  });
});

describe("several values", () => {
  it("count together when the list closes", async () => {
    const { button, names, press, onChange, type, active } = await open({ source: sourceOf(countries), multiple: true, value: '["IT"]' });
    // Those chosen before come first.
    await waitFor(() => { expect(names()).toEqual(["ItalyIT", "GermanyDE", "FranceFR"]); });
    expect(screen.getByRole("listbox").getAttribute("aria-multiselectable")).toBe("true");
    press("ArrowDown");
    press("Enter");
    expect(screen.getByRole("option", { name: /Germany/ }).getAttribute("aria-selected")).toBe("true");
    press("ArrowUp");
    expect(active()).toBe("ItalyIT");
    press("Enter");
    type("Atlantis");
    await waitFor(() => { expect(names()).toEqual(["Add “Atlantis”"]); });
    press("Enter");
    expect(onChange).not.toHaveBeenCalled();
    act(() => { fireEvent.click(button); });
    expect(onChange.mock.calls).toEqual([['["DE","Atlantis"]']]);
  });

  it("stay in view if the shown part of the list does not have them", async () => {
    const { names, press, type } = await open({ source: sourceOf(countries), multiple: true });
    type("Atlantis");
    await waitFor(() => { expect(names()).toEqual(["Add “Atlantis”"]); });
    press("Enter");
    await waitFor(() => { expect(names()).toEqual(["Atlantis", "GermanyDE", "FranceFR", "ItalyIT"]); });
    fireEvent.click(screen.getByRole("option", { name: "Atlantis" }));
    expect(names()).toEqual(["GermanyDE", "FranceFR", "ItalyIT"]);
  });

  it("are typed or pasted without a list, and checked", async () => {
    const { names, press, onChange, type, search } = await open({ multiple: true, type: "integer" });
    type("x");
    expect(screen.getByRole("status").textContent).toBe("Enter a whole number.");
    expect(names()).toEqual([]);
    type("7");
    press("Enter");
    expect(names()).toEqual(["7"]);
    fireEvent.paste(search, { clipboardData: { getData: () => "8, 9\n10\t7" } });
    expect(names()).toEqual(["7", "8", "9", "10"]);
    press("Backspace");
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(onChange.mock.calls).toEqual([['["7","8","9"]']]);
  });

  it("are summed up if they are many", async () => {
    const { button } = await open({ multiple: true, value: '["a","b","c","d"]' });
    expect(button.textContent).toBe("a, b +2");
    expect(button.title).toBe("a, b, c, d");
  });
});
