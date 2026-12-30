import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { expect, it, vi } from "vitest";

import type { FoundChoices } from "../sql/choices";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import { FilterBar } from "./FilterBar";

vi.mock("../ui/useWide", () => ({ useWide: () => false, useVeryWide: () => false }));

const declare = (name: string, changes: Partial<ParameterDeclaration> = {}): ParameterDeclaration => ({
  name,
  label: "",
  type: "text",
  defaultValue: null,
  required: false,
  ...changes,
});

it("gives a phone one line that says what is chosen, and opens the fields", () => {
  const onApply = vi.fn();
  const filters = [
    declare("period", { label: "Period", type: "period", defaultValue: "last-7-days" }),
    declare("city", { label: "City" }),
    declare("size"),
  ];
  render(<FilterBar filters={filters} values={{ city: "Rome" }} expensive={false} onApply={onApply} />);
  const toggle = screen.getByRole("button", { name: /^Filters/ });
  expect(toggle.textContent).toBe("Filters Period: Last 7 days · City: Rome");
  expect(screen.queryByRole("form", { name: "Filters" })).toBeNull();
  fireEvent.click(toggle);
  expect(toggle.getAttribute("aria-expanded")).toBe("true");
  expect(screen.getByRole("form", { name: "Filters" })).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Reset" }));
  expect(onApply).toHaveBeenCalledWith({});
});

it("takes one line of a phone from the first filter on, unless the cards wait for a value", () => {
  const toggle = () => screen.getByRole("button", { name: /^Filters/ });
  const { unmount } = render(<FilterBar filters={[declare("city")]} values={{}} expensive={false} onApply={vi.fn()} />);
  expect([toggle().textContent, toggle().getAttribute("aria-expanded")]).toEqual(["Filters None set", "false"]);
  unmount();
  render(<FilterBar filters={[declare("city", { required: true })]} values={{}} expensive={false} onApply={vi.fn()} />);
  expect(toggle().getAttribute("aria-expanded")).toBe("true");
  // It does not close below the hand of whoever enters it.
  fireEvent.change(screen.getByLabelText(/^city/), { target: { value: "Rome" } });
  expect(toggle().getAttribute("aria-expanded")).toBe("true");
});

it("has Reset only while there is something to reset, and keeps the place of the keyboard", () => {
  function Page() {
    const [values, setValues] = useState<ParameterInput>({});
    return (
      <FilterBar filters={[declare("city", { label: "City" })]} values={values} expensive={false} onApply={setValues} />
    );
  }
  render(<Page />);
  fireEvent.click(screen.getByRole("button", { name: /^Filters/ }));
  const reset = () => screen.queryByRole("button", { name: "Reset" });
  expect(reset()).toBeNull();
  fireEvent.change(field(/^City/), { target: { value: "Rome" } });
  act(() => {
    reset()?.focus();
  });
  fireEvent.click(screen.getByRole("button", { name: "Reset" }));
  expect(field(/^City/).value).toBe("");
  expect(document.activeElement).toBe(reset());
  expect(reset()?.getAttribute("aria-disabled")).toBe("true");
  // Another window has the focus for a while, and the button is still the active one here.
  fireEvent.blur(screen.getByRole("button", { name: "Reset" }));
  expect(document.activeElement).toBe(reset());
  act(() => {
    field(/^City/).focus();
  });
  expect(reset()).toBeNull();
});

it("shows the default once another value took its place, and which cards change", () => {
  const filters = [
    declare("city", { label: "City", defaultValue: "Rome" }),
    declare("size", { label: "Size", defaultValue: "large" }),
  ];
  const hint = (label: RegExp) =>
    screen
      .getByLabelText(label)
      .getAttribute("aria-describedby")
      ?.split(" ")
      .map((id) => document.getElementById(id)?.textContent)
      .join("");
  render(
    <FilterBar
      filters={filters}
      values={{ city: "Milan" }}
      expensive={false}
      hints={{ size: "Shoes" }}
      reach={{
        city: { filtered: ["Orders"], others: ["Places"] },
        size: { filtered: [], others: ["Orders", "Places"] },
      }}
      onApply={vi.fn()}
    />,
  );
  expect(hint(/^City/)).toBe("Default: Rome · All cards except Places");
  expect(hint(/^Size/)).toBe("Shoes · Does not filter any cards here");
});

it("offers no empty choice for a filter that needs a value", () => {
  const yes = (changes: Partial<ParameterDeclaration>) =>
    declare("paid", { label: "Paid", type: "boolean", ...changes });
  const options = () => screen.getAllByRole("option").map(({ textContent }) => textContent);
  const { unmount } = render(
    <FilterBar filters={[yes({ required: true })]} values={{}} expensive={false} onApply={vi.fn()} />,
  );
  expect(options()).toEqual(["Choose a value", "True", "False"]);
  unmount();
  render(<FilterBar filters={[yes({})]} values={{ paid: "true" }} expensive={false} onApply={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: /^Filters/ }));
  expect(options()).toEqual(["No filter", "True", "False"]);
});

it("says what is wrong with a value and which cards the filter reaches", () => {
  render(
    <FilterBar
      filters={[declare("size", { label: "Size", type: "integer" })]}
      values={{ size: "x" }}
      expensive={false}
      reach={{ size: { filtered: ["Orders"], others: ["Places"] } }}
      onApply={vi.fn()}
    />,
  );
  const described = field(/^Size/)
    .getAttribute("aria-describedby")
    ?.split(" ")
    .map((id) => document.getElementById(id)?.textContent);
  expect(described).toEqual(["All cards except Places", expect.stringMatching(/whole number/i)]);
});

/** A bar whose values are in an address with a history, as on a dashboard. The test answers for the list of cities. */
function openWithHistory(country: ParameterDeclaration, first: ParameterInput, expensive = false) {
  const city = declare("city", { label: "City", choices: { from: "", hidden: true, depends_on: [{ on: "country" }] } });
  const history = [first];
  const answers: ((cities: readonly string[]) => Promise<void>)[] = [];
  let back: () => void = () => undefined;
  function Page() {
    const [values, setValues] = useState(first);
    back = () => {
      history.pop();
      setValues(history.at(-1) ?? {});
    };
    return (
      <FilterBar
        filters={[country, city, declare("size", { label: "Size" })]}
        values={values}
        expensive={expensive}
        reach={{ city: { filtered: ["Orders"], others: ["Places"] } }}
        loadList={(_, { selected }) =>
          new Promise<FoundChoices>((resolve) => {
            answers.push(async (cities) => {
              resolve({
                choices: [],
                selected: cities.filter((value) => selected.includes(value)).map((value) => ({ value, label: value })),
                more: false,
              });
              await Promise.resolve();
            });
          })
        }
        onApply={(next) => {
          history.push(next);
          setValues(next);
        }}
      />
    );
  }
  render(<Page />);
  fireEvent.click(screen.getByRole("button", { name: /^Filters/ }));
  return {
    history,
    answer: async (cities: readonly string[]) => {
      await act(async () => {
        await answers.shift()?.(cities);
      });
    },
    asked: () => answers.length,
    goBack: () => {
      act(() => {
        back();
      });
    },
  };
}

const field = (name: RegExp) => screen.getByLabelText<HTMLInputElement>(name);
const chosenCity = () => screen.getByRole("button", { name: /^City: / }).getAttribute("aria-label");

it("applies a typed value and what it takes away once, when the field is left", async () => {
  const { history, answer, asked, goBack } = openWithHistory(declare("country", { label: "Country" }), {
    country: "IT",
    city: "Rome",
  });
  fireEvent.change(field(/^Country/), { target: { value: "D" } });
  fireEvent.change(field(/^Country/), { target: { value: "DE" } });
  expect([asked(), history.length, chosenCity()]).toEqual([0, 1, "City: Rome"]);
  fireEvent.blur(field(/^Country/));
  expect([asked(), history.length]).toEqual([1, 1]);
  await answer(["Bonn"]);
  await waitFor(() => {
    expect(history).toEqual([{ country: "IT", city: "Rome" }, { country: "DE" }]);
  });
  expect(screen.getByText(/^Taken away/).textContent).toMatch(
    /: Rome\. It has no value now\. All cards except Places$/,
  );
  expect(chosenCity()).toBe("City: No filter");
  // One step back is exactly what was there.
  goBack();
  expect([field(/^Country/).value, chosenCity()]).toEqual(["IT", "City: Rome"]);
  expect(asked()).toBe(0);
  expect(screen.queryByText(/Taken away/)).toBeNull();
});

it("does not overwrite what somebody types while the list is asked", async () => {
  const { history, answer } = openWithHistory(declare("country", { label: "Country" }), {
    country: "IT",
    city: "Rome",
  });
  fireEvent.change(field(/^Country/), { target: { value: "DE" } });
  fireEvent.blur(field(/^Country/));
  fireEvent.change(field(/^Size/), { target: { value: "la" } });
  await answer([]);
  await waitFor(() => {
    expect(history.at(-1)).toEqual({ country: "DE" });
  });
  expect(field(/^Size/).value).toBe("la");
  fireEvent.change(field(/^Size/), { target: { value: "large" } });
  fireEvent.blur(field(/^Size/));
  expect(history.at(-1)).toEqual({ country: "DE", size: "large" });
});

it("forgets what it asked after Reset and after Back", async () => {
  const { history, answer, goBack } = openWithHistory(declare("country", { label: "Country" }), {
    country: "IT",
    city: "Rome",
  });
  fireEvent.change(field(/^Country/), { target: { value: "DE" } });
  fireEvent.blur(field(/^Country/));
  fireEvent.click(screen.getByRole("button", { name: "Reset" }));
  await answer([]);
  expect(history).toEqual([{ country: "IT", city: "Rome" }, {}]);
  goBack();
  fireEvent.change(field(/^Size/), { target: { value: "large" } });
  fireEvent.blur(field(/^Size/));
  expect(history).toHaveLength(2);
  fireEvent.change(field(/^Country/), { target: { value: "DE" } });
  fireEvent.blur(field(/^Country/));
  goBack();
  await answer([]);
  expect(history).toEqual([{ country: "IT", city: "Rome" }]);
  expect([field(/^Country/).value, chosenCity()]).toEqual(["IT", "City: Rome"]);
});

it("waits for the button if the cards take long, and for the list", async () => {
  const { history, answer } = openWithHistory(
    declare("country", { label: "Country" }),
    { country: "IT", city: "Rome" },
    true,
  );
  fireEvent.change(field(/^Country/), { target: { value: "DE" } });
  fireEvent.blur(field(/^Country/));
  await answer([]);
  await waitFor(() => {
    expect(chosenCity()).toBe("City: No filter");
  });
  expect(history).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  expect(history.at(-1)).toEqual({ country: "DE" });
});
