import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { FoundChoices, LoadList } from "../sql/choices";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import { ParameterInputs, ParameterPanel } from "./Parameters";

const since: ParameterDeclaration = {
  name: "since",
  label: "Ordered since",
  type: "date",
  defaultValue: "2026-01-01",
  required: true,
};
const minimum: ParameterDeclaration = {
  name: "minimum",
  label: "",
  type: "number",
  defaultValue: null,
  required: false,
};
const paid: ParameterDeclaration = {
  name: "paid",
  label: "Paid",
  type: "boolean",
  defaultValue: "true",
  required: false,
};

describe("ParameterInputs", () => {
  it("has a field for each parameter that suits its type, and submits on Enter", () => {
    const onSubmit = vi.fn();
    const onChange = vi.fn();
    function Example() {
      const [values, setValues] = useState<ParameterInput>({});
      return (
        <ParameterInputs
          parameters={[since, minimum, paid]}
          values={values}
          onSubmit={onSubmit}
          onChange={(next) => {
            setValues(next);
            onChange(next);
          }}
        />
      );
    }
    render(<Example />);
    expect(screen.getByLabelText("Ordered since (default 2026-01-01)")).toHaveProperty("type", "date");
    fireEvent.change(screen.getByLabelText("minimum (optional)"), { target: { value: "12345678901234567890.10" } });
    fireEvent.change(screen.getByLabelText("Paid"), { target: { value: "false" } });
    expect(onChange).toHaveBeenLastCalledWith({ minimum: "12345678901234567890.10", paid: "false" });
    fireEvent.submit(screen.getByRole("form", { name: "Parameters" }));
    expect(onSubmit).toHaveBeenCalledOnce();
  });

  it("shows what is wrong at the field", () => {
    render(
      <ParameterInputs
        parameters={[minimum]}
        values={{ minimum: "x" }}
        problems={{ minimum: "Enter a number." }}
        onChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    );
    const field = screen.getByLabelText("minimum (optional)");
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(field.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Enter a number.");
  });
});

describe("a list that depends on another value", () => {
  const country: ParameterDeclaration = {
    name: "country",
    label: "Country",
    type: "text",
    defaultValue: null,
    required: false,
    choices: {
      from: "values",
      values: [
        { value: "IT", label: "Italy" },
        { value: "DE", label: "" },
      ],
    },
  };
  const typedCountry: ParameterDeclaration = {
    name: "country",
    label: "Country",
    type: "text",
    defaultValue: null,
    required: false,
  };
  const cities: ParameterDeclaration = {
    name: "cities",
    label: "Cities",
    type: "text",
    defaultValue: null,
    required: false,
    multiple: true,
    choices: { from: "", hidden: true, depends_on: [{ on: "country" }] },
  };
  const city: ParameterDeclaration = { ...cities, multiple: false };
  const inCountry: Record<string, readonly string[]> = { IT: ["Rome", "Milan"], DE: ["Bonn"], Rome: ["Centro"] };

  function open(
    initial: ParameterInput,
    parameters: readonly ParameterDeclaration[] = [country, cities],
    load?: LoadList,
  ) {
    const loadList = vi.fn<LoadList>(
      load ??
        ((_, { selected, values }) => {
          const found =
            inCountry[String(values.city ?? values.country)] ??
            (values.country === undefined ? Object.values(inCountry).flat() : []);
          const all = found.map((value) => ({ value, label: value }));
          return Promise.resolve({
            choices: all,
            selected: all.filter(({ value }) => selected.includes(value)),
            more: false,
          });
        }),
    );
    const [onChange, onCount, onSubmit] = [vi.fn(), vi.fn(), vi.fn()];
    let put: (values: ParameterInput) => void = () => undefined;
    function Example() {
      const [values, setValues] = useState<ParameterInput>(initial);
      const [round, setRound] = useState(0);
      put = (next) => {
        setValues(next);
        setRound(round + 1);
      };
      return (
        <ParameterInputs
          parameters={parameters}
          values={values}
          round={round}
          loadList={loadList}
          onCount={onCount}
          onSubmit={(next) => {
            onSubmit(next, values);
          }}
          onChange={(next) => {
            setValues(next);
            onChange(next);
          }}
        />
      );
    }
    render(<Example />);
    return {
      loadList,
      onChange,
      onCount,
      onSubmit,
      putBack: (values: ParameterInput) => {
        act(() => {
          put(values);
        });
      },
    };
  }
  const choose = async (name: RegExp) => {
    fireEvent.click(screen.getByRole("button", { name: /^Country: / }));
    fireEvent.click(await screen.findByRole("option", { name }));
  };

  it("loses the values that it does not have any more, says so, and then everything counts once", async () => {
    const { loadList, onChange, onCount } = open({ country: "IT", cities: '["Rome","Milan"]' });
    await choose(/DE/);
    expect(onCount).not.toHaveBeenCalled();
    expect(
      await screen.findByText(
        "Taken away, because the list does not have it any more: Rome, Milan. It has no value now.",
      ),
    ).toBeDefined();
    expect(onChange.mock.calls).toEqual([
      [{ country: "DE", cities: '["Rome","Milan"]' }],
      [{ country: "DE", cities: "" }],
    ]);
    expect(onCount.mock.calls).toEqual([[{ country: "DE", cities: "" }]]);
    expect(loadList.mock.calls).toMatchObject([
      ["cities", { selected: ["Rome", "Milan"], values: { country: "DE" } }, expect.anything()],
    ]);
    expect(screen.getByRole("button", { name: "Cities: No value" })).toBeDefined();
  });

  it("keeps the values that are still there", async () => {
    const { onCount } = open({ cities: '["Rome","Bonn"]' });
    await choose(/Italy/);
    expect(await screen.findByText(/it any more: Bonn\.$/)).toBeDefined();
    expect(onCount.mock.calls).toEqual([[{ country: "IT", cities: '["Rome"]' }]]);
  });

  it("is not asked about half a word", async () => {
    const { loadList, onCount, onSubmit } = open({ country: "DE", cities: '["Rome"]' }, [typedCountry, cities]);
    const field = screen.getByLabelText(/^Country/);
    for (const text of ["", "I", "IT"]) {
      fireEvent.change(field, { target: { value: text } });
    }
    expect(screen.getByRole("button", { name: "Cities: Rome" })).toBeDefined();
    expect(loadList).not.toHaveBeenCalled();
    fireEvent.blur(field);
    await waitFor(() => {
      expect(onCount.mock.calls).toEqual([[{ country: "IT", cities: '["Rome"]' }]]);
    });
    expect(loadList.mock.calls).toMatchObject([["cities", { values: { country: "IT" } }, expect.anything()]]);

    // Enter submits once the list was asked, with what is left.
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.submit(field);
    expect(onSubmit).not.toHaveBeenCalled();
    const left = { country: "DE", cities: "" };
    await waitFor(() => {
      expect(onSubmit.mock.calls).toEqual([[left, left]]);
    });
    expect(onCount).toHaveBeenCalledTimes(1);
  });

  it("is not asked if a field has its old text again", async () => {
    const { loadList, onCount } = open({ country: "DE", cities: '["Oslo"]' }, [typedCountry, cities]);
    const field = screen.getByLabelText(/^Country/);
    fireEvent.change(field, { target: { value: "D" } });
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.blur(field);
    await act(async () => {
      await Promise.resolve();
    });
    expect(loadList).not.toHaveBeenCalled();
    expect(onCount.mock.calls.filter(([values]) => (values as ParameterInput).cities !== '["Oslo"]')).toEqual([]);
  });

  it("leaves alone what somebody chooses while it is asked", async () => {
    let waits = true;
    const { onCount, loadList } = open({ country: "IT", cities: '["Rome"]' }, [country, cities], (_, { selected }) =>
      selected.length > 0 && waits
        ? new Promise(() => undefined)
        : Promise.resolve({ choices: [{ value: "Bonn", label: "Bonn" }], selected: [], more: false }),
    );
    await choose(/DE/);
    fireEvent.click(screen.getByRole("button", { name: "Cities: Rome" }));
    fireEvent.click(await screen.findByRole("option", { name: "Bonn" }));
    waits = false;
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    // What they had before is still checked.
    await waitFor(() => {
      expect(onCount.mock.calls).toEqual([[{ country: "DE", cities: '["Bonn"]' }]]);
    });
    expect(loadList.mock.lastCall?.[1].selected).toEqual(["Rome"]);
  });

  it("is asked after the lists on which it depends itself", async () => {
    const district: ParameterDeclaration = {
      ...city,
      name: "district",
      label: "District",
      choices: { from: "", hidden: true, depends_on: [{ on: "country" }, { on: "city" }] },
    };
    const { loadList, onCount } = open({ country: "IT", city: "Rome", district: "Centro" }, [
      district,
      { ...city, name: "city", label: "City" },
      country,
    ]);
    await choose(/DE/);
    await waitFor(() => {
      expect(onCount.mock.calls).toEqual([[{ country: "DE", city: "", district: "" }]]);
    });
    expect(loadList.mock.calls.map(([name, { values }]) => [name, values])).toEqual([
      ["city", { country: "DE" }],
      ["district", { country: "DE" }],
    ]);
  });

  it("keeps what could not be checked, and says so", async () => {
    const { onCount } = open({ cities: '["Rome"]' }, [country, cities], () => Promise.reject(new Error("no")));
    await choose(/Italy/);
    expect(await screen.findByText("It could not be checked whether the list still has Rome.")).toBeDefined();
    expect(onCount.mock.calls).toEqual([[{ country: "IT", cities: '["Rome"]' }]]);
  });

  it("keeps the values of a list that is too long to check", async () => {
    const { onCount } = open({ cities: '["Rome","Oslo"]' }, [country, cities], () =>
      Promise.resolve({ choices: [], selected: [], unchecked: ["Rome"], more: true }),
    );
    await choose(/Italy/);
    expect(
      await screen.findByText(
        "Taken away, because the list does not have it any more: Oslo. The list is too long to check whether it still has Rome.",
      ),
    ).toBeDefined();
    expect(onCount.mock.calls).toEqual([[{ country: "IT", cities: '["Rome"]' }]]);
  });

  it("says that it does not have a default, which nobody can take away", async () => {
    const { onCount } = open({}, [country, { ...cities, defaultValue: '["Bonn"]' }]);
    await choose(/Italy/);
    expect(await screen.findByText("The list does not have the default for this choice: Bonn.")).toBeDefined();
    expect(onCount.mock.calls).toEqual([[{ country: "IT" }]]);
  });

  it("changes nothing once the values were put back from outside", async () => {
    let answer: (found: FoundChoices) => void = () => undefined;
    const { onCount, putBack, loadList } = open(
      { country: "IT", cities: '["Rome"]' },
      [country, cities],
      () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    );
    await choose(/DE/);
    expect(loadList).toHaveBeenCalledTimes(1);
    // They look like those on the screen, and are what somebody had before.
    putBack({ country: "DE", cities: '["Rome"]' });
    await act(async () => {
      answer({ choices: [], selected: [], more: false });
      await Promise.resolve();
    });
    expect(screen.getByRole("button", { name: "Cities: Rome" })).toBeDefined();
    expect(onCount).not.toHaveBeenCalled();
    expect(screen.queryByText(/Taken away/)).toBeNull();
  });
});

describe("ParameterPanel", () => {
  it("drops a default that the new type cannot read", () => {
    const onChange = vi.fn();
    render(<ParameterPanel parameters={[since]} onChange={onChange} />);
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: "number" } });
    expect(onChange).toHaveBeenLastCalledWith({ ...since, type: "number", defaultValue: null });
    fireEvent.change(screen.getByLabelText("Type"), { target: { value: "text" } });
    expect(onChange).toHaveBeenLastCalledWith({ ...since, type: "text" });
  });

  it("explains how to write a parameter when there is none", () => {
    const { container } = render(<ParameterPanel parameters={[]} onChange={vi.fn()} />);
    expect(container.textContent).toContain("{{name}}");
  });
});
