import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { ParameterDeclaration } from "../sql/parameters";
import { FilterBar } from "./FilterBar";

vi.mock("../ui/useWide", () => ({ useWide: () => false, useVeryWide: () => false }));

const declare = (name: string, changes: Partial<ParameterDeclaration> = {}): ParameterDeclaration =>
  ({ name, label: "", type: "text", defaultValue: null, required: false, ...changes });

it("gives a phone one line that says what is chosen, and opens the fields", () => {
  const onApply = vi.fn();
  const filters = [declare("period", { label: "Period", type: "period", defaultValue: "last-7-days" }), declare("city", { label: "City" }), declare("size")];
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
