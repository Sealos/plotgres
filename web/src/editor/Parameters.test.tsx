import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { LoadList } from "../sql/choices";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import { ParameterInputs, ParameterPanel } from "./Parameters";

const since: ParameterDeclaration = { name: "since", label: "Ordered since", type: "date", defaultValue: "2026-01-01", required: true };
const minimum: ParameterDeclaration = { name: "minimum", label: "", type: "number", defaultValue: null, required: false };
const paid: ParameterDeclaration = { name: "paid", label: "Paid", type: "boolean", defaultValue: "true", required: false };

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
          onChange={(next) => { setValues(next); onChange(next); }}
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
      <ParameterInputs parameters={[minimum]} values={{ minimum: "x" }} problems={{ minimum: "Enter a number." }} onChange={vi.fn()} onSubmit={vi.fn()} />,
    );
    const field = screen.getByLabelText("minimum (optional)");
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(field.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Enter a number.");
  });
});

describe("a list that depends on another value", () => {
  const country: ParameterDeclaration = { name: "country", label: "Country", type: "text", defaultValue: null, required: false, choices: { from: "values", values: [{ value: "IT", label: "Italy" }, { value: "DE", label: "" }] } };
  const cities: ParameterDeclaration = { name: "cities", label: "Cities", type: "text", defaultValue: null, required: false, multiple: true, choices: { from: "", hidden: true, depends_on: [{ on: "country" }] } };
  const inCountry: Record<string, readonly string[]> = { IT: ["Rome", "Milan"], DE: ["Bonn"] };

  function open(initial: ParameterInput) {
    const loadList = vi.fn<LoadList>((_, { selected, values }) => {
      const found = inCountry[String(values.country)] ?? Object.values(inCountry).flat();
      const all = found.map((value) => ({ value, label: value }));
      return Promise.resolve({ choices: all, selected: all.filter(({ value }) => selected.includes(value)), more: false });
    });
    const onChange = vi.fn();
    function Example() {
      const [values, setValues] = useState<ParameterInput>(initial);
      return <ParameterInputs parameters={[country, cities]} values={values} loadList={loadList} onSubmit={vi.fn()} onChange={(next, name) => { setValues(next); onChange(next, name); }} />;
    }
    render(<Example />);
    return { loadList, onChange };
  }
  const choose = async (name: RegExp) => {
    fireEvent.click(screen.getByRole("button", { name: /^Country: / }));
    fireEvent.click(await screen.findByRole("option", { name }));
  };

  it("loses the values that it does not have any more, and says so", async () => {
    const { loadList, onChange } = open({ country: "IT", cities: '["Rome","Milan"]' });
    await choose(/DE/);
    expect(await screen.findByText("Taken away, because the list does not have it any more: Rome, Milan. It has no value now.")).toBeDefined();
    expect(onChange.mock.calls).toEqual([[{ country: "DE", cities: '["Rome","Milan"]' }, "country"], [{ country: "DE", cities: "" }, "cities"]]);
    expect(loadList.mock.calls).toMatchObject([["cities", { selected: ["Rome", "Milan"], values: { country: "DE" } }, expect.anything()]]);
    expect(screen.getByRole("button", { name: "Cities: No value" })).toBeDefined();
  });

  it("keeps the values that are still there", async () => {
    const { onChange } = open({ cities: '["Rome","Bonn"]' });
    await choose(/Italy/);
    expect(await screen.findByText(/it any more: Bonn\.$/)).toBeDefined();
    expect(onChange).toHaveBeenLastCalledWith({ country: "IT", cities: '["Rome"]' }, "cities");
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
