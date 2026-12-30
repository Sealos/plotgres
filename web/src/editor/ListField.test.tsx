import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Choice, ChoiceSource, FoundChoices } from "../sql/choices";
import { ListField } from "./ListField";

const countries: readonly Choice[] = [
  { value: "DE", label: "Germany" },
  { value: "FR", label: "France" },
  { value: "IT", label: "Italy" },
];

function sourceOf(choices: readonly Choice[], changes: { only?: boolean } = {}) {
  const load = vi.fn(({ search, selected }: Parameters<ChoiceSource["load"]>[0]): Promise<FoundChoices> =>
    Promise.resolve({
      choices: choices.filter(({ label }) => label.toLowerCase().includes(search.toLowerCase())),
      selected: choices.filter(({ value }) => selected.includes(value)),
      more: false,
    }),
  );
  return { key: "1", hasLabels: true, only: false, ...changes, load };
}

async function open(props: Partial<Parameters<typeof ListField>[0]> = {}) {
  const onChange = vi.fn();
  const onSubmit = vi.fn((event: React.SyntheticEvent) => {
    event.preventDefault();
  });
  render(
    <form onSubmit={onSubmit}>
      <ListField name="c" label="Country" type="text" value="" multiple={false} onChange={onChange} {...props} />
    </form>,
  );
  const button = screen.getByRole("button", { name: /^Country: / });
  fireEvent.click(button);
  const search = await screen.findByRole("combobox");
  await waitFor(() => {
    expect(screen.getByRole("listbox").getAttribute("aria-busy")).toBe("false");
  });
  const names = () =>
    within(screen.getByRole("listbox"))
      .queryAllByRole("option")
      .map((option) => option.textContent);
  /** The option that Enter would choose, as a screen reader hears it. */
  const active = () => document.getElementById(search.getAttribute("aria-activedescendant") ?? "")?.textContent;
  const type = (text: string) => {
    fireEvent.change(search, { target: { value: text } });
  };
  const press = (key: string) => {
    fireEvent.keyDown(search, { key });
  };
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
    await waitFor(() => {
      expect(names()).toEqual(["FranceFR", "Use “fran”"]);
    });
    expect(source.load.mock.calls.map(([{ search }]) => search)).toEqual(["", "fran"]);
    fireEvent.click(screen.getByRole("option", { name: "Use “fran”" }));
    expect(onChange).toHaveBeenCalledWith("fran");
  });

  it("waits for the answer if Enter is pressed before it is there", async () => {
    const { onChange, type, press } = await open({ source: sourceOf(countries) });
    type("ital");
    press("Enter"); // The list still begins with Germany.
    expect(onChange).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["IT"]]);
    });
  });

  it("is only one of the list if nothing else is allowed", async () => {
    const { names, type, press, onChange } = await open({ source: sourceOf(countries, { only: true }) });
    type("Spain");
    await screen.findByText("Nothing in the list matches.");
    expect(names()).toEqual([]);
    press("Enter");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("shows its label once that is known, and can be taken away", async () => {
    const { button, onChange } = await open({ source: sourceOf(countries), value: "IT" });
    await waitFor(() => {
      expect(button.textContent).toBe("Italy");
    });
    expect(button.getAttribute("aria-label")).toBe("Country: Italy");
    fireEvent.click(screen.getByRole("button", { name: "Clear the value" }));
    expect(onChange).toHaveBeenCalledWith("");
  });

  it("says why the list is not there, and loads it again", async () => {
    let fails = true;
    const source = sourceOf(countries);
    const load = vi.fn((...request: Parameters<ChoiceSource["load"]>) =>
      fails ? Promise.reject(new Error("no")) : source.load(request[0]),
    );
    const { names } = await open({ source: { ...source, load } });
    expect(screen.getByRole("status").getAttribute("data-problem")).toBe("true");
    fails = false;
    fireEvent.click(screen.getByRole("button", { name: "Load again" }));
    await waitFor(() => {
      expect(names()).toHaveLength(3);
    });
    expect(load.mock.lastCall?.[0]).toMatchObject({ refresh: true });
  });
});

describe("an exact match", () => {
  const numbers = ["15", "25", "5"].map((value) => ({ value, label: value }));

  it("comes first, so that Enter chooses it", async () => {
    const { onChange, names, type, press } = await open({
      source: { ...sourceOf(numbers), hasLabels: false },
      type: "integer",
    });
    type("5");
    await waitFor(() => {
      expect(names()).toEqual(["5", "15", "25"]);
    });
    press("Enter");
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["5"]]);
    });
  });

  it("is no number that only has it inside", async () => {
    const { onChange, names, type, press } = await open({
      source: { ...sourceOf(numbers.slice(0, 2)), hasLabels: false },
      type: "integer",
    });
    type("5");
    await waitFor(() => {
      expect(names()).toEqual(["Use “5”", "15", "25"]);
    });
    press("Enter");
    expect(onChange.mock.calls).toEqual([["5"]]);
  });

  it("comes first by its label, and what was typed can be used all the same", async () => {
    const countries = [
      { value: "JP", label: "Japan" },
      { value: "7", label: "an" },
    ];
    const { onChange, names, type } = await open({ source: sourceOf(countries) });
    type("an");
    await waitFor(() => {
      expect(names()).toEqual(["an7", "Use “an”", "JapanJP"]);
    });
    fireEvent.click(screen.getByRole("option", { name: "Use “an”" }));
    expect(onChange.mock.calls).toEqual([["an"]]);
  });

  it("is found although a long list does not show it", async () => {
    const source = sourceOf(numbers, { only: true });
    source.load.mockImplementation(({ search, selected }) =>
      Promise.resolve({
        choices: numbers.slice(0, search === "" ? 3 : 2),
        selected: numbers.filter(({ value }) => selected.includes(value)),
        more: true,
      }),
    );
    const { onChange, names, type, press } = await open({ source });
    type("5");
    await waitFor(() => {
      expect(names()).toEqual(["5", "15", "25"]);
    });
    press("Enter");
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["5"]]);
    });
  });

  it("counts for the keys that run too", async () => {
    const { onChange, names, type, search } = await open({ source: sourceOf(countries) });
    type("Italy");
    await waitFor(() => {
      expect(names()[0]).toBe("ItalyIT");
    });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["IT"]]);
    });
  });

  it("can be used if a list that allows nothing else is too long to know it", async () => {
    const source = sourceOf([], { only: true });
    source.load.mockImplementation(({ selected }) =>
      Promise.resolve({ choices: [], selected: [], unchecked: selected, more: true }),
    );
    const { onChange, names, type, press } = await open({ source, value: "9" });
    expect(await screen.findByText("It could not be checked whether the list has 9.")).toBeDefined();
    type("5");
    await waitFor(() => {
      expect(names()).toEqual(["Use “5”"]);
    });
    expect(screen.getByText("The list is too long to search all of it.")).toBeDefined();
    press("Enter");
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["5"]]);
    });
  });
});

describe("a name in a list of numbers", () => {
  const years: readonly Choice[] = [
    { value: "7", label: "2024" },
    { value: "8", label: "1999" },
    { value: "9", label: "Before 1999" },
  ];
  const bothKeys = ["Enter", "Mod+Enter"] as const;

  it.each(bothKeys)("comes before the number that was typed, with %s", async (keys) => {
    const { onChange, names, type, search } = await open({ source: sourceOf(years), type: "integer" });
    const enter = () => {
      fireEvent.keyDown(search, { key: "Enter", ctrlKey: keys === "Mod+Enter" });
    };
    type("2024");
    await waitFor(() => {
      expect(names()).toEqual(["20247", "Use “2024”"]);
    });
    enter();
    expect(onChange.mock.calls).toEqual([["7"]]);
  });

  it.each(bothKeys)("is enough by its beginning, but not by what is inside of it, with %s", async (keys) => {
    const { onChange, names, type, search } = await open({ source: sourceOf(years), type: "integer", multiple: true });
    type("199");
    await waitFor(() => {
      expect(names()).toEqual(["19998", "Add “199”", "Before 19999"]);
    });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: keys === "Mod+Enter" });
    if (keys === "Enter") {
      fireEvent.click(screen.getByRole("button", { name: "Done" }));
    }
    expect(onChange.mock.calls).toEqual([['["8"]']]);
  });

  it("is not taken for a text that only has it inside", async () => {
    const cities = ["New York", "Yorkshire"].map((value) => ({ value, label: value }));
    const { onChange, names, type, search } = await open({
      source: { ...sourceOf(cities.slice(0, 1)), hasLabels: false },
    });
    type("York");
    await waitFor(() => {
      expect(names()).toEqual(["Use “York”", "New York"]);
    });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["York"]]);
    });
  });

  it("comes after a text that begins with it", async () => {
    const cities = ["New York", "Yorkshire"].map((value) => ({ value, label: value }));
    const { names, type } = await open({ source: { ...sourceOf(cities), hasLabels: false } });
    type("York");
    await waitFor(() => {
      expect(names()).toEqual(["Yorkshire", "Use “York”", "New York"]);
    });
  });

  it("does not make a longer number of one that is complete", async () => {
    const { names, type } = await open({
      source: { ...sourceOf(["50", "5000"].map((value) => ({ value, label: value }))), hasLabels: false },
      type: "integer",
    });
    type("5");
    await waitFor(() => {
      expect(names()).toEqual(["Use “5”", "50", "5000"]);
    });
  });
});

describe("the keys that run", () => {
  it("wait for the list, and take what Enter would take", async () => {
    const { onChange, type, search } = await open({ source: sourceOf(countries) });
    type("ital");
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    expect(onChange).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(onChange.mock.calls).toEqual([["IT"]]);
    });
  });

  it("never take a value away", async () => {
    const { onChange, search, type, names } = await open({
      source: sourceOf(countries),
      multiple: true,
      value: '["IT"]',
    });
    type("italy");
    await waitFor(() => {
      expect(names()).toEqual(["ItalyIT", "Add “italy”"]);
    });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  it("take what the arrows moved to", async () => {
    const { onChange, press, search } = await open({ source: sourceOf(countries), multiple: true, value: '["IT"]' });
    press("ArrowDown");
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    expect(onChange.mock.calls).toEqual([['["IT","DE"]']]);
  });
});

describe("a list that somebody may not see", () => {
  const refused = {
    ...sourceOf([], { only: true }),
    hasLabels: false,
    load: vi.fn(() => Promise.reject(new Error("no access"))),
  };

  it("says nothing about the default, which always works", async () => {
    render(
      <ListField
        name="c"
        label="City"
        type="text"
        value=""
        fallback="Rome"
        multiple={false}
        source={refused}
        onChange={vi.fn()}
      />,
    );
    await act(async () => {
      await Promise.resolve();
    });
    expect(refused.load).not.toHaveBeenCalled();
    expect(screen.queryByText(/could not be checked/)).toBeNull();
  });

  it("says nothing about it if names were asked for", async () => {
    render(
      <ListField
        name="c"
        label="City"
        type="text"
        value=""
        fallback="Rome"
        multiple={false}
        source={{ ...refused, hasLabels: true }}
        onChange={vi.fn()}
      />,
    );
    await waitFor(() => {
      expect(refused.load).toHaveBeenCalled();
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(screen.queryByText(/could not be checked/)).toBeNull();
  });

  it("says that another value could not be checked", async () => {
    render(
      <ListField
        name="c"
        label="City"
        type="text"
        value="Oslo"
        fallback="Rome"
        multiple={false}
        source={refused}
        onChange={vi.fn()}
      />,
    );
    expect(await screen.findByText("It could not be checked whether the list has Oslo.")).toBeDefined();
  });
});

describe("several values", () => {
  it("count together when the list closes", async () => {
    const { button, names, press, onChange, type, active } = await open({
      source: sourceOf(countries),
      multiple: true,
      value: '["IT"]',
    });
    // Those chosen before come first.
    await waitFor(() => {
      expect(names()).toEqual(["ItalyIT", "GermanyDE", "FranceFR"]);
    });
    expect(screen.getByRole("listbox").getAttribute("aria-multiselectable")).toBe("true");
    press("ArrowDown");
    press("Enter");
    expect(screen.getByRole("option", { name: /Germany/ }).getAttribute("aria-selected")).toBe("true");
    press("ArrowUp");
    expect(active()).toBe("ItalyIT");
    press("Enter");
    type("Atlantis");
    await waitFor(() => {
      expect(names()).toEqual(["Add “Atlantis”"]);
    });
    press("Enter");
    expect(onChange).not.toHaveBeenCalled();
    act(() => {
      fireEvent.click(button);
    });
    expect(onChange.mock.calls).toEqual([['["DE","Atlantis"]']]);
  });

  it("stay in view if the shown part of the list does not have them", async () => {
    const { names, press, type } = await open({ source: sourceOf(countries), multiple: true });
    type("Atlantis");
    await waitFor(() => {
      expect(names()).toEqual(["Add “Atlantis”"]);
    });
    press("Enter");
    await waitFor(() => {
      expect(names()).toEqual(["Atlantis", "GermanyDE", "FranceFR", "ItalyIT"]);
    });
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
