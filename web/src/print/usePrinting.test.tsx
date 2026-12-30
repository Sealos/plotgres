import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { usePrinting } from "./usePrinting";

const print = vi.fn();
beforeEach(() => {
  print.mockReset();
  vi.stubGlobal("print", print);
});

function Page({ pending = 0, text = "Numbers", hidesAddress = false }) {
  const printing = usePrinting({ pending: () => pending, sheet: () => <p>{`${text} on paper`}</p>, hidesAddress });
  return (
    <>
      <button type="button" onClick={printing.print}>
        Print
      </button>
      {printing.element}
    </>
  );
}

const press = () => fireEvent.keyDown(document.body, { key: "p", ctrlKey: true });

it("waits for the answers, also with the keyboard, and then prints what is there", async () => {
  const { rerender } = render(<Page pending={2} text="Old" />);
  // The browser does not open its own dialog.
  expect(press()).toBe(false);
  expect(await screen.findByText("Waiting for 2 results before printing.")).toBeDefined();
  expect(screen.queryByText("Old on paper")).toBeNull();
  rerender(<Page text="New" />);
  await waitFor(() => {
    expect(print).toHaveBeenCalledTimes(1);
  });
  expect(screen.getByText("New on paper")).toBeDefined();
  // The sheet stays as it is, and goes once somebody uses the page.
  rerender(<Page text="Newest" />);
  expect(screen.getByText("New on paper")).toBeDefined();
  fireEvent.pointerDown(document.body);
  expect(screen.queryByText(/on paper/)).toBeNull();
});

it("can stop waiting, with or without paper", async () => {
  render(<Page pending={1} />);
  fireEvent.click(screen.getByRole("button", { name: "Print" }));
  fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  expect(screen.queryByText(/Waiting/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Print" }));
  fireEvent.click(await screen.findByRole("button", { name: "Print without it" }));
  await waitFor(() => {
    expect(print).toHaveBeenCalledTimes(1);
  });
});

it("has the sheet at once if the menu of the browser prints, and a new one the next time", () => {
  const { rerender } = render(<Page text="Old" />);
  act(() => {
    window.dispatchEvent(new Event("beforeprint"));
  });
  expect(screen.getByText("Old on paper")).toBeDefined();
  act(() => {
    window.dispatchEvent(new Event("afterprint"));
  });
  rerender(<Page text="New" />);
  act(() => {
    window.dispatchEvent(new Event("beforeprint"));
  });
  expect(screen.getByText("New on paper")).toBeDefined();
});

it("keeps the secret part of an address off the paper, and gives it back", async () => {
  window.location.hash = "#secret?city=Bari";
  render(<Page hidesAddress />);
  let printed = "";
  print.mockImplementation(() => {
    printed = window.location.href;
  });
  press();
  await waitFor(() => {
    expect(print).toHaveBeenCalledTimes(1);
  });
  expect(printed).not.toContain("secret");
  window.dispatchEvent(new Event("afterprint"));
  expect(window.location.hash).toBe("#secret?city=Bari");
  window.location.hash = "";
});

it("prints what it waited for, whatever happens while it is drawn", async () => {
  window.location.hash = "#secret";
  const { rerender } = render(<Page text="Awaited" hidesAddress />);
  let printed: (string | null)[] = [];
  print.mockImplementation(() => {
    // As browsers do it, before the page draws again.
    window.dispatchEvent(new Event("beforeprint"));
    printed = [screen.getByText(/on paper/).textContent, window.location.hash];
    window.dispatchEvent(new Event("afterprint"));
  });
  press();
  await screen.findByText("Awaited on paper");
  rerender(<Page text="Loading" pending={1} hidesAddress />);
  window.location.hash = "#secret?city=Bari";
  await waitFor(() => {
    expect(print).toHaveBeenCalledTimes(1);
  });
  expect(printed).toEqual(["Awaited on paper", ""]);
  expect(window.location.hash).toBe("#secret?city=Bari");
  window.location.hash = "";
});
