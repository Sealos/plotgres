import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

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
    expect(screen.getByLabelText("Ordered since")).toHaveProperty("type", "date");
    expect(screen.getByText("Default: 2026-01-01")).toBeDefined();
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
