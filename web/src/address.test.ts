import { afterEach, expect, it, vi } from "vitest";

/** The path is read once, when the app starts. */
async function startBelow(path?: string) {
  vi.resetModules();
  if (path === undefined) {
    delete document.documentElement.dataset.path;
  } else {
    document.documentElement.dataset.path = path;
  }
  return import("./address");
}

afterEach(async () => {
  await startBelow();
});

it("changes nothing at the root of the host", async () => {
  const { fromElsewhere, onServer, pagesBegin, storageName, withoutPath } = await startBelow();
  expect([
    pagesBegin,
    onServer("/api/map"),
    fromElsewhere("/shared"),
    fromElsewhere(),
    storageName("theme"),
    withoutPath("/embed"),
  ]).toEqual(["/", "/api/map", `${location.origin}/shared`, location.origin, "plotgres.theme", "/embed"]);
});

it("puts the path before every address, and into every name in the storage", async () => {
  const { fromElsewhere, onServer, pagesBegin, storageName, withoutPath } = await startBelow("/team/analytics");
  expect([
    pagesBegin,
    onServer("/api/map"),
    fromElsewhere("/shared"),
    fromElsewhere(),
    storageName("theme"),
    withoutPath("/team/analytics/embed"),
    withoutPath("/team/analytics2/embed"),
  ]).toEqual([
    "/team/analytics/",
    "/team/analytics/api/map",
    `${location.origin}/team/analytics/shared`,
    `${location.origin}/team/analytics`,
    "plotgres:/team/analytics:theme",
    "/embed",
    "/team/analytics2/embed",
  ]);
});

it("asks the server below the path", async () => {
  await startBelow("/analytics");
  const asked: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string) => {
      asked.push(address);
      return Promise.resolve(Response.json({ status: "ready" }));
    }),
  );
  const [{ createApiClient }, { askAhead }, { fetchReadiness }, { loadShared }, { publicDoor }] = await Promise.all([
    import("./api/client"),
    import("./api/ahead"),
    import("./readiness"),
    import("./shared/api"),
    import("./shared/door"),
  ]);
  const api = createApiClient({ onSignedOut: () => undefined });
  const { signal } = new AbortController();
  askAhead("/api/account");
  await api.request("/api/account"); // Takes the answer that was asked for ahead.
  await api.request("/api/dashboards");
  await fetchReadiness(signal);
  await loadShared(publicDoor("token"), signal);
  expect(asked).toEqual([
    "/analytics/api/account",
    "/analytics/api/dashboards",
    "/analytics/readyz",
    "/analytics/api/public/dashboard",
  ]);
});

it("gives other sites the whole address, and compares only the origin of a message", async () => {
  await startBelow("/analytics");
  const { embedCode, linkAddress } = await import("./sharing/embed");
  expect(linkAddress("https://example.com/analytics", "t")).toBe("https://example.com/analytics/shared#t");
  const code = embedCode("https://example.com/analytics", "t", "Sales", "dark");
  expect(code).toContain('<iframe src="https://example.com/analytics/embed?theme=dark#t"');
  expect(code).toContain('if (origin !== "https://example.com" ||');
});

it("leads to pages below the path from a text that a visitor sees", async () => {
  await startBelow("/analytics");
  const { FormattedText } = await import("./richtext/FormattedText");
  const { renderToStaticMarkup } = await import("react-dom/server");
  const { createElement } = await import("react");
  const text = renderToStaticMarkup(
    createElement(FormattedText, { text: "[ours](/dashboards/1) and [another](https://example.org/x)" }),
  );
  expect(text).toContain('href="/analytics/dashboards/1"');
  expect(text).toContain('href="https://example.org/x"');
});

it("takes only links to this Plotgres into a folder", async () => {
  await startBelow("/analytics");
  const { droppedItems, startDrag } = await import("./app/moving");
  const id = "00000000-0000-4000-8000-000000000001";
  const drop = (text: string) =>
    droppedItems({ getData: (type: string) => (type === "text/uri-list" ? text : "") } as unknown as DataTransfer);
  expect(drop(`${location.origin}/analytics/questions/${id}`)).toEqual([{ kind: "question", id }]);
  expect(drop(`${location.origin}/questions/${id}`)).toEqual([]);
  // A drag of several items can come from the window of another Plotgres too, which can have items with the same identifiers.
  const dragged = new Map<string, string>();
  const transfer = {
    setData: (type: string, text: string) => dragged.set(type, text),
    getData: (type: string) => dragged.get(type) ?? "",
  } as unknown as DataTransfer;
  startDrag(transfer, [
    { kind: "question", id },
    { kind: "dashboard", id },
  ]);
  expect(droppedItems(transfer)).toEqual([
    { kind: "question", id },
    { kind: "dashboard", id },
  ]);
  await startBelow("/staging");
  const staging = await import("./app/moving");
  expect(staging.droppedItems(transfer)).toEqual([]);
});
