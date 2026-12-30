import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { type Page, PagedView } from "./PagedView";

afterEach(() => {
  vi.unstubAllGlobals();
});

interface Numbers extends Page {
  numbers: readonly number[];
}

it("forgets later pages when the first one is loaded again, so that nothing is missing between them", async () => {
  const page = (numbers: readonly number[], next_before: string | null) => () =>
    Response.json({ numbers, next_before });
  const { routes } = serve({ "GET /list": page([5, 4], "4"), "GET /list?before=4": page([3, 2], "2") });
  const show = (renewals: number) => (
    <ToastProvider>
      <SessionContext value={testSession({ renewals })}>
        <PagedView<Numbers, number>
          path="/list"
          itemsOf={({ numbers }) => numbers}
          loading="Loading"
          failed="Failed"
          more="More"
        >
          {(items) => <p>{items.join(" ")}</p>}
        </PagedView>
      </SessionContext>
    </ToastProvider>
  );
  const { rerender } = render(show(0));
  fireEvent.click(await screen.findByRole("button", { name: "More" }));
  expect(await screen.findByText("5 4 3 2")).toBeDefined();
  // Four more came meanwhile, and the person signed in again.
  routes["GET /list"] = page([9, 8], "8");
  rerender(show(1));
  expect(await screen.findByText("9 8")).toBeDefined();
});
