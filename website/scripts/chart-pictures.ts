import { eventOf, events } from "../../web/demo/src/events.ts";
import { chartFiles, dashboards, pictureOf, questions, themes } from "../src/chart-examples.ts";
import type { Page } from "./browser.ts";

/** What images.ts has. */
interface Tools {
  /** The address of Plotgres. */
  app: string;
  page: Page;
  send: <T extends object = { id: string }>(
    path: string,
    body: object,
    method?: string,
    accessToken?: string,
  ) => Promise<T>;
  take: (name: string, has: { text: string }, part?: string) => Promise<void>;
  waitFor: (what: string, ready: string) => Promise<void>;
  connection: object;
  password: string;
}

/** Takes the pictures of docs/chart-examples.md: of each example and of each whole dashboard, light and dark. */
export async function takeChartExamples({ app, page, send, take, waitFor, connection, password }: Tools) {
  // The files are applied as `plotgres apply` does it, to the shop of the demo.
  const { id: demoShop } = await send("/api/connections", {
    ...connection,
    name: "Shop of the demo",
    database: "demo_shop",
  });
  for (const event of events) {
    await send("/api/events", eventOf(event));
  }
  await send("/api/api-settings", { enabled: true }, "PUT");
  const { secret } = await send<{ secret: string }>("/api/account/tokens", {
    name: "Files",
    scopes: ["files:write"],
    expires_in_days: 1,
    password,
  });
  const files = chartFiles.map(({ path, content }) => ({
    path,
    content: content.replaceAll(/^( *connection(?:_id)?): Shop$/gm, `$1: ${demoShop}`),
  }));
  const apply = (plan: string) =>
    send<{ plan: string; applied: boolean; problems: object[] }>(
      "/api/files/apply",
      { files, part: "library", plan },
      "POST",
      secret,
    );
  const { plan } = await apply("");
  const { applied, problems } = await apply(plan);
  if (!applied) {
    throw new Error(`The examples of charts cannot be applied: ${JSON.stringify(problems)}`);
  }
  const listed = await send<{ questions: { id: string; name: string; connection: { id: string } }[] }>(
    "/api/questions",
    {},
    "GET",
  );
  // Those of the other pictures can have the same names.
  const questionIds = new Map(
    listed.questions.filter(({ connection: { id } }) => id === demoShop).map(({ id, name }) => [name, id]),
  );
  const dashboardIds = new Map(
    (await send<{ dashboards: { id: string; name: string }[] }>("/api/dashboards", {}, "GET")).dashboards.map(
      ({ id, name }) => [name, id],
    ),
  );
  const heights = new Map([
    ...dashboards.flatMap(({ cards = [] }) => cards).map(({ question, height }) => [question, height] as const),
    // Beside others they have more room than they need alone.
    ["delivery-days-by-carrier", 6],
    ["products-to-order", 4],
    ["visit-to-payment", 5],
  ]);

  /** Whether every card on the screen has what it shows. */
  const drawn = `[...document.querySelectorAll("main section[aria-label]")].every((card) => card.getBoundingClientRect().top > innerHeight ||
    card.querySelector("canvas, table, [role=img], [role=list], [role=application], [role=grid]") !== null || /\\d/.test(card.innerText.replace(card.ariaLabel, "")))`;
  // Before there are others beside them.
  for (const { id, name } of dashboards) {
    for (const theme of themes) {
      await page.setTheme(theme, true);
      await page.resize(1200, 1000, 2);
      await page.open(`${app}/dashboards/${dashboardIds.get(name)}`);
      await waitFor(`dashboard ${name}`, `document.querySelector("main section[aria-label]")`);
      await waitFor(`charts of ${name}`, drawn);
      await take(pictureOf(id, theme).replace(/\.webp$/, ""), { text: name });
    }
  }

  /** The text of the page is 736 pixels wide. A chart is drawn on less, so that a phone still shows letters that people can read. */
  const widthOf = (type: string) => (["table", "pivot", "cohort"].includes(type) ? 736 : 600);
  for (const { id, name, visualization } of questions) {
    const { id: single } = await send("/api/dashboards", {
      name,
      description: "",
      refresh_seconds: null,
      filters: [],
      cards: [
        {
          kind: "question",
          question_id: questionIds.get(name),
          title: "",
          x: 0,
          y: 0,
          width: 12,
          height: heights.get(id),
        },
      ],
    });
    const card = `main section[aria-label=${JSON.stringify(name)}]`;
    for (const theme of themes) {
      await page.setTheme(theme, true);
      await page.resize(1200, 900, 2);
      await page.open(`${app}/dashboards/${single}`);
      await waitFor(`card ${name}`, `document.querySelector(${JSON.stringify(card)})`);
      const width = await page.evaluate<number>(
        `document.querySelector(${JSON.stringify(card)}).getBoundingClientRect().width`,
      );
      await page.resize(Math.round(1200 - width + widthOf(visualization!.type)), 900, 2);
      await waitFor(`chart ${name}`, drawn);
      await take(pictureOf(id, theme).replace(/\.webp$/, ""), { text: name }, card);
    }
  }
}
