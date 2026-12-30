import { configure, fireEvent, getConfig, render, screen, waitFor } from "@testing-library/react";
import { use } from "react";
import { createMemoryRouter, RouterProvider, useSearchParams } from "react-router";
import { afterAll, beforeAll, expect, it } from "vitest";

import { SearchField } from "./SearchField";
import { useListSearch } from "./useListSearch";

// React renders by its own clock here, as in a browser. With act(), nothing could be typed in the middle of it.
const before = { ...getConfig() };
beforeAll(() => {
  configure({
    eventWrapper: (send) => {
      send();
    },
  });
});
afterAll(() => {
  configure(before);
});

/** Rendering an address with such a search ends only when its promise does, as on a slow computer. */
const slow = new Map<string, Promise<void>>();
const begun = new Set<string>();

function waitOf(search: string) {
  begun.add(search);
  return slow.get(search);
}

/** Makes an address slow. What it returns ends that. */
function slowDown(search: string): () => void {
  let end = () => {
    /* Set at once. */
  };
  slow.set(
    search,
    new Promise((resolve) => {
      end = resolve;
    }),
  );
  return end;
}

function Slow({ search }: { search: string }) {
  const wait = waitOf(search);
  if (wait !== undefined) {
    use(wait);
  }
  return <output>{search}</output>;
}

function Page() {
  const [params] = useSearchParams();
  const [text, setText] = useListSearch();
  return (
    <>
      <SearchField label="Search" value={text} onChange={setText} />
      <Slow search={params.get("search") ?? ""} />
    </>
  );
}

function open(address: string) {
  const router = createMemoryRouter([{ path: "/", element: <Page /> }], { initialEntries: [address] });
  render(<RouterProvider router={router} />);
  const field = screen.getByRole<HTMLInputElement>("searchbox", { name: "Search" });
  return {
    router,
    field,
    type: (value: string) => {
      fireEvent.change(field, { target: { value } });
    },
    /** The address has it, but the page may still be on its way there. */
    sent: (search: string) =>
      waitFor(() => {
        expect(new URLSearchParams(router.state.location.search).get("search") ?? "").toBe(search);
      }),
    shown: (search: string) =>
      waitFor(() => {
        expect(screen.getByRole("status").textContent).toBe(search);
      }),
  };
}

it("stays empty when it is cleared while the page still changes to the last search", async () => {
  const end = slowDown("old");
  const { field, type, sent, shown } = open("/?search=first");
  type("old");
  await sent("old");
  await waitFor(() => {
    expect(begun).toContain("old");
  });
  type("");
  end();
  await sent("");
  await shown("");
  expect(field.value).toBe("");
});

it("keeps what was typed last when the page shows an earlier search after that", async () => {
  const end = slowDown("late");
  const { field, type, sent, shown } = open("/?search=first");
  type("late");
  await sent("late");
  await waitFor(() => {
    expect(begun).toContain("late");
  });
  type("last");
  await sent("last");
  end();
  await shown("last");
  expect(field.value).toBe("last");
  await sent("last");
});

it("shows the search of another address that is opened", async () => {
  const { router, field, type, sent, shown } = open("/?search=orders");
  expect(field.value).toBe("orders");
  type("orders by region");
  await sent("orders by region");
  await shown("orders by region");
  await router.navigate("/?search=orders");
  await shown("orders");
  expect(field.value).toBe("orders");
  await router.navigate("/");
  await shown("");
  expect(field.value).toBe("");
});
