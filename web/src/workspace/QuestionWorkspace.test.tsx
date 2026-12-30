import { fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { QuestionWorkspace } from "./QuestionWorkspace";

vi.mock("../ui/useWide", () => ({ useWide: () => true, useVeryWide: () => true, useWidest: () => true }));

beforeEach(() => {
  localStorage.clear();
});

it("opens its pane once for each object, and leaves it closed after that", () => {
  const workspace = (wanted: object | undefined) => (
    <QuestionWorkspace
      title="Orders"
      browser={() => <p>Pane</p>}
      browserWanted={wanted}
      execution={{ state: "idle" }}
      view="table"
      onRun={vi.fn()}
      onCancel={vi.fn()}
      onViewChange={vi.fn()}
      chart={() => null}
    />
  );
  let shown = workspace(undefined);
  const router = createMemoryRouter([{ path: "*", Component: () => shown }]);
  const { rerender } = render(<RouterProvider router={router} />);
  const show = (wanted: object | undefined) => {
    shown = workspace(wanted);
    rerender(<RouterProvider key={String(Math.random())} router={router} />);
  };
  const press = () => {
    fireEvent.keyDown(document.body, { key: "b" });
  };
  expect(screen.getByText("Pane")).toBeDefined();
  press();
  expect(screen.queryByText("Pane")).toBeNull();
  show({});
  expect(screen.getByText("Pane")).toBeDefined();
  press();
  expect(screen.queryByText("Pane")).toBeNull();
});
