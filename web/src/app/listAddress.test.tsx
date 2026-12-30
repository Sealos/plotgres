import { configure, fireEvent, getConfig, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider, useSearchParams } from "react-router";
import { afterAll, beforeAll, beforeEach, expect, it } from "vitest";

import { SideFilters } from "../shell/SideList";
import { ActiveFilters, PhoneFilters } from "./ActiveFilters";
import { facetsOf, readFacets } from "./library";
import { SearchField } from "./SearchField";
import { Tags } from "./Tags";
import { useListSearch } from "./useListSearch";

// React renders by its own clock here, as in a browser. With act(), nothing could be pressed in the middle of it.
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

// jsdom leaves it to Node, and the types of the web app do not have it. React uses it here to go on after a pause.
const { setImmediate } = globalThis as unknown as { setImmediate: (act: () => void) => void };

/** Longer than the pause after which the address has what was typed. */
const settled = () =>
  new Promise((resolve) => {
    setTimeout(resolve, 700);
  });

function stayBusy(milliseconds: number) {
  const end = performance.now() + milliseconds;
  while (performance.now() < end) {
    /* As a long list on a slow computer. */
  }
}

/** What happens when the page first begins to draw an address, by that address. */
const whenDrawn = new Map<string, () => void>();
beforeEach(() => {
  whenDrawn.clear();
});

function Busy({ address }: { address: string }) {
  const act = whenDrawn.get(address);
  whenDrawn.delete(address);
  act?.();
  return <output>{address}</output>;
}

const offered = {
  ...facetsOf([]),
  total: 2,
  tags: [
    { id: "rare", name: "rare", count: 1 },
    { id: "common", name: "common", count: 1 },
  ],
  authors: [
    { id: "u1", name: "Ada", count: 1 },
    { id: "u2", name: "Grace", count: 1 },
  ],
};

function Page() {
  const [params] = useSearchParams();
  const [text, setText] = useListSearch();
  const facets = readFacets(params);
  return (
    <>
      <SearchField label="Search" value={text} onChange={setText} />
      <Busy address={params.toString()} />
      <SideFilters kind="questions" offered={offered} folders={[]} facets={facets} canDrop={false} />
      <ActiveFilters facets={facets} folders={[]} offered={offered} />
      <PhoneFilters offered={offered} folders={[]} />
      <section aria-label="Rows">
        <Tags tags={["in-row"]} />
      </section>
    </>
  );
}

function open(address: string, basename = "/") {
  let arrive = () => {
    /* Set below. */
  };
  const loaded = new Promise<void>((resolve) => {
    arrive = resolve;
  });
  const router = createMemoryRouter(
    [
      { path: "/questions", element: <Page /> },
      {
        path: "/slow",
        lazy: async () => {
          await loaded;
          return { element: <p>Another page</p> };
        },
      },
    ],
    { initialEntries: [address], basename },
  );
  render(<RouterProvider router={router} />);
  const field = screen.getByRole<HTMLInputElement>("searchbox", { name: "Search" });
  return {
    router,
    field,
    arrive,
    type: (value: string) => {
      fireEvent.change(field, { target: { value } });
    },
    address: () => router.state.location.pathname + router.state.location.search,
    drawn: (search: string) =>
      waitFor(() => {
        expect(screen.getByRole("status").textContent).toBe(search);
      }),
  };
}
const link = (name: string | RegExp) => screen.getByRole<HTMLAnchorElement>("link", { name });
const filter = () => link(/^rare/);

it("keeps a cleared search cleared when a filter is pressed while the page still changes", async () => {
  const { field, type, address, drawn } = open("/questions?search=old");
  let pressed = false;
  // React pauses after such a long component, and goes on with the page only after the press.
  whenDrawn.set("", () => {
    setImmediate(() => {
      pressed = screen.getByRole("status").textContent === "search=old";
      fireEvent.click(filter());
    });
    stayBusy(60);
  });
  type("");
  await drawn("tag=rare");
  await settled();
  expect(pressed).toBe(true);
  expect(field.value).toBe("");
  expect(address()).toBe("/questions?tag=rare");
});

it("keeps a filter, and the search that was cleared just before, when the pause ends before the page has changed", async () => {
  const { field, type, address, drawn } = open("/questions?search=old");
  // The second one is where the link led before it knew what was typed.
  for (const pressed of ["tag=rare", "search=old&tag=rare"]) {
    whenDrawn.set(pressed, () => {
      stayBusy(400);
    });
  }
  type("");
  fireEvent.click(filter());
  await drawn("tag=rare");
  await settled();
  expect(field.value).toBe("");
  expect(address()).toBe("/questions?tag=rare");
});

it("takes what was just typed along with a tag in a row, and Back returns to the list before", async () => {
  const { router, field, type, address, drawn } = open("/questions?search=old");
  type("new");
  fireEvent.click(link("in-row"));
  expect(address()).toBe("/questions?search=new&tag=in-row");
  await drawn("search=new&tag=in-row");
  await settled();
  expect(field.value).toBe("new");
  expect(address()).toBe("/questions?search=new&tag=in-row");
  await router.navigate(-1);
  await drawn("search=old");
  expect(field.value).toBe("old");
  await router.navigate(1);
  await drawn("search=new&tag=in-row");
  expect(field.value).toBe("new");
});

it("takes what was just typed along when a filter is removed, or chosen on a phone", async () => {
  const { field, type, address, drawn } = open("/questions?search=old&tag=rare");
  type("new");
  fireEvent.click(link("Remove the filter rare"));
  expect(address()).toBe("/questions?search=new");
  await drawn("search=new");
  type("");
  fireEvent.change(screen.getByRole("combobox", { name: "Tag" }), { target: { value: "common" } });
  expect(address()).toBe("/questions?tag=common");
  await drawn("tag=common");
  expect(field.value).toBe("");
});

it("has the other filters of the column beside the page on a phone too", async () => {
  const { address } = open("/questions?search=old");
  expect(screen.queryByRole("combobox", { name: "Connection" })).toBeNull();
  fireEvent.change(screen.getByLabelText("Author"), { target: { value: "u2" } });
  expect(address()).toBe("/questions?search=old&author=u2");
  await waitFor(() => {
    expect(link("Remove the filter Grace")).toBeDefined();
  });
  fireEvent.change(screen.getByLabelText("Author"), { target: { value: "" } });
  expect(address()).toBe("/questions?search=old");
});

it("has the search as it is typed in the address of a link, also for a new tab", async () => {
  const { router, type, address } = open("/base/questions?search=old", "/base");
  const start = router.state.location;
  type("new");
  // Nothing waits here, so the pause cannot end: only the field has it.
  expect(filter().getAttribute("href")).toBe("/base/questions?search=new&tag=rare");
  expect(router.state.location).toBe(start);
  expect(link("in-row").getAttribute("href")).toBe("/base/questions?search=new&tag=in-row");
  for (const held of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { button: 1 }]) {
    // True: it is left to the browser, which opens the address of the link.
    let left = false;
    window.addEventListener(
      "click",
      (event) => {
        left = !event.defaultPrevented;
        event.preventDefault();
      },
      { once: true },
    );
    fireEvent.click(filter(), held);
    expect(left).toBe(true);
  }
  expect(router.state.location).toBe(start);
  await waitFor(() => {
    expect(address()).toBe("/base/questions?search=new");
  });
});

it("keeps what was typed in the field until the page shows another address that is opened", async () => {
  const { router, field, type, drawn } = open("/questions?search=old");
  const seen: string[] = [];
  whenDrawn.set("search=third", () => {
    setImmediate(() => {
      seen.push(screen.getByRole("status").textContent, field.value);
    });
    stayBusy(60);
  });
  type("new");
  void router.navigate("/questions?search=third");
  await drawn("search=third");
  expect(seen).toEqual(["search=old", "new"]);
  expect(field.value).toBe("third");
  // Nothing of it is left for the next one.
  await router.navigate("/questions");
  await drawn("");
  await settled();
  expect(field.value).toBe("");
  expect(router.state.location.search).toBe("");
});

it("does not stop a page that is being opened when the pause ends", async () => {
  const { router, type, address, arrive } = open("/questions");
  type("new");
  void router.navigate("/slow");
  await settled();
  expect(router.state.navigation.location?.pathname).toBe("/slow");
  arrive();
  expect(await screen.findByText("Another page")).toBeDefined();
  await settled();
  expect(address()).toBe("/slow");
});
