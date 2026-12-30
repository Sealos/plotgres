// What somebody waits for in the browser: the first chart, the cards on the screen, the whole dashboard, and a changed
// filter. run.ts starts the two versions and calls this. See docs/development.md.
import { type Browser, type BrowserContext, type CDPSession, chromium, type Page } from "@playwright/test";

/** One of the versions that are compared. */
export interface Measured {
  readonly name: string;
  readonly url: string;
  readonly cookie: string;
  read: <T>(method: string, path: string, body?: object) => Promise<T>;
}

interface Tools<Version extends Measured> {
  versions: readonly Version[];
  parts: readonly string[];
  repeats: number;
  /** The program of a browser, if that of Playwright is not installed. */
  browserPath: string;
  /** How the versions reach PostgreSQL. */
  host: string;
  /** How many queries of the dashboard PostgreSQL has begun, and how many of them it stopped before their end. */
  queries: () => { begun: number; cancelled: number };
  /** Writes down all values of a figure. */
  note: (what: string, version: Version, values: readonly number[]) => void;
}

export const browserParts = ["routes", "start", "board", "filter", "result", "slow"];

const cards = 24;
/** Each query takes at least this long, in seconds, so that the order of the cards matters more than the computer. */
const querySeconds = 0.2;
const manyRows = 20_000;
const changes = 10;
/** Milliseconds from one of the quick changes to the next, so that the queries of each one have begun. */
const pause = 150;

/** As the tools of Chrome call it: 1.44 Mbit/s and 562 ms for each request. */
const slow4G = { offline: false, latency: 562.5, downloadThroughput: 180_000, uploadThroughput: 84_375 };
const sizes = { desktop: { width: 1440, height: 900 }, phone: { width: 390, height: 844 } };
type Size = keyof typeof sizes;

interface Content {
  dashboard: string;
  table: string;
  chart: string;
}

async function fill(version: Measured, host: string): Promise<Content> {
  const connection = await version.read<{ id: string }>("POST", "/api/connections", {
    name: "Boards",
    host,
    port: 5432,
    database: "shop",
    username: "reader",
    password: "reader",
    tls_mode: "disable",
    ca_certificate: "",
    max_connections: 8,
    statement_timeout_seconds: 60,
    row_limit: 50_000,
    byte_limit_megabytes: 50,
    time_zone: "UTC",
    default_access: "sql",
    expose_user_identity: false,
  });
  const question = async (name: string, sql: string, type: string, parameters: object[] = []) =>
    (
      await version.read<{ id: string }>("POST", "/api/questions", {
        connection_id: connection.id,
        name,
        description: "",
        kind: "sql",
        sql,
        parameters,
        visualization:
          type === "table"
            ? { type }
            : {
                type,
                x_column: "day",
                show_legend: true,
                series: ["orders", "returns"].map((column) => ({ column, label: "" })),
              },
      })
    ).id;
  const days = (rows: number) =>
    `SELECT date '2020-01-01' + n AS day, 100 + n * 7 % 50 AS orders, n * 3 % 20 AS returns` +
    `, {{shift}}::integer AS shift FROM pg_sleep(${String(querySeconds)}), generate_series(1, ${String(rows)}) n`;
  const shift = { name: "shift", label: "Shift", type: "integer", default_value: "0", required: false };
  const kinds = ["line", "bar", "area", "table"];
  const questions = await Promise.all(kinds.map((type) => question(`Measured ${type}`, days(60), type, [shift])));
  const { id: dashboard } = await version.read<{ id: string }>("POST", "/api/dashboards", {
    name: "Measured in the browser",
    description: "",
    filters: [{ name: "shift", label: "Shift", type: "integer", default_value: "0" }],
    cards: Array.from({ length: cards }, (_, index) => ({
      kind: "question",
      question_id: questions[index % kinds.length],
      title: `Card ${String(index + 1)}`,
      x: 6 * (index % 2),
      y: 5 * Math.floor(index / 2),
      width: 6,
      height: 5,
      mappings: [{ parameter: "shift", filter: "shift" }],
    })),
  });
  const many = `SELECT timestamp '2020-01-01' + n * interval '1 hour' AS day, 100 + n * 7 % 50 AS orders, n * 3 % 20 AS returns FROM generate_series(1, ${String(manyRows)}) n`;
  return {
    dashboard,
    table: await question("Many rows", many, "table"),
    chart: await question("Many points", many, "line"),
  };
}

type What = "first" | "screen" | "all";

/** Waits in the page until cards show their present result, and returns when that was, in milliseconds since the page began. */
const drawn = async (page: Page, what: What, timeout = 120_000): Promise<number> => {
  const handle = await page.waitForFunction(
    (wanted) => {
      const all = [...document.querySelectorAll("section[aria-busy]")].filter(
        (card) => card.closest('[data-kind="question"]') !== null,
      );
      const isDone = (card: Element) =>
        card.getAttribute("aria-busy") === "false" &&
        card.querySelector("[data-outdated]") === null &&
        card.querySelector("canvas, [role=gridcell]") !== null;
      const isOnScreen = (card: Element) => {
        const { top, bottom } = card.getBoundingClientRect();
        return bottom > 0 && top < window.innerHeight;
      };
      const due = wanted === "all" ? all : all.filter(isOnScreen);
      const isReady =
        wanted === "first"
          ? due.some((card) => isDone(card) && card.querySelector("canvas") !== null)
          : due.length > 0 && due.every(isDone);
      return isReady && performance.now();
    },
    what,
    { polling: "raf", timeout },
  );
  return Number(await handle.jsonValue());
};

const now = (page: Page) => page.evaluate(() => performance.now());

/** A page, and what it asks the server. */
class Watch {
  readonly page: Page;
  readonly session: CDPSession;
  /** Of JavaScript and styles, as they were sent. */
  bytes = 0;
  /** The runs of cards, in the order in which they began. */
  readonly runs: string[] = [];

  constructor(page: Page, session: CDPSession) {
    this.page = page;
    this.session = session;
    const files = new Set<string>();
    session.on("Network.requestWillBeSent", ({ request }) => {
      const card = /\/cards\/([^/]+)\/run$/.exec(request.url)?.[1];
      if (card !== undefined) {
        this.runs.push(card);
      }
    });
    session.on("Network.responseReceived", ({ requestId, type }) => {
      if (type === "Script" || type === "Stylesheet") {
        files.add(requestId);
      }
    });
    session.on("Network.loadingFinished", ({ requestId, encodedDataLength }) => {
      this.bytes += files.has(requestId) ? encodedDataLength : 0;
    });
  }

  async metric(name: string): Promise<number> {
    const { metrics } = await this.session.send("Performance.getMetrics");
    return metrics.find((metric) => metric.name === name)?.value ?? NaN;
  }

  /** The largest heap while something happens, in megabytes. */
  async peakHeap(act: () => Promise<unknown>): Promise<number> {
    let peak = 0;
    let isOver = false;
    const look = async () => {
      while (!isOver) {
        peak = Math.max(peak, await this.metric("JSHeapUsedSize"));
        await new Promise((resolve) => {
          setTimeout(resolve, 100);
        });
      }
    };
    const looking = look();
    try {
      await act();
    } finally {
      isOver = true;
      await looking;
    }
    return peak / 1e6;
  }
}

async function open(browser: Browser, version: Measured, size: Size): Promise<BrowserContext> {
  const context = await browser.newContext({
    viewport: sizes[size],
    reducedMotion: "reduce",
    ...(size === "phone" ? { hasTouch: true, isMobile: true, deviceScaleFactor: 3 } : {}),
  });
  const [name = "", value = ""] = version.cookie.split("=");
  await context.addCookies([{ name, value, url: version.url }]);
  return context;
}

async function watch(context: BrowserContext, isSlow = false): Promise<Watch> {
  const page = await context.newPage();
  const session = await context.newCDPSession(page);
  await session.send("Network.enable");
  await session.send("Performance.enable");
  if (isSlow) {
    await session.send("Network.emulateNetworkConditions", slow4G);
    await session.send("Emulation.setCPUThrottlingRate", { rate: 4 });
  }
  return new Watch(page, session);
}

/** The cards whose place is on the screen now, in the order of the dashboard. */
const placesOnScreen = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll("section[aria-busy]")].flatMap((card, index) => {
      const { top, bottom } = card.getBoundingClientRect();
      return bottom > 0 && top < window.innerHeight ? [index] : [];
    }),
  );

export async function measureBrowser<Version extends Measured>({
  versions,
  parts,
  repeats,
  browserPath,
  host,
  queries,
  note,
}: Tools<Version>) {
  const browser = await chromium.launch(browserPath === "" ? {} : { executablePath: browserPath });
  const contents = new Map<Version, Content>();
  const order = new Map<Version, readonly string[]>();
  for (const version of versions) {
    const content = await fill(version, host);
    contents.set(version, content);
    const { cards: saved } = await version.read<{ cards: { id: string; x: number; y: number }[] }>(
      "GET",
      `/api/dashboards/${content.dashboard}`,
    );
    order.set(
      version,
      [...saved].sort((a, b) => a.y - b.y || a.x - b.x).map(({ id }) => id),
    );
  }
  const values = new Map<string, Map<Version, number[]>>();
  const add = (what: string, version: Version, value: number) => {
    const all = values.get(what) ?? new Map<Version, number[]>();
    values.set(what, all.set(version, [...(all.get(version) ?? []), value]));
  };
  const content = (version: Version) => contents.get(version) ?? { dashboard: "", table: "", chart: "" };
  const address = (version: Version) => `${version.url}/dashboards/${content(version).dashboard}`;

  const start = async (version: Version, isSlow = false) => {
    const context = await open(browser, version, "desktop");
    for (const kind of ["cold", "warm"]) {
      const seen = await watch(context, isSlow);
      const what = `Open a dashboard ${kind}${isSlow ? ", slow" : ""}`;
      await seen.page.goto(address(version), { timeout: 120_000 });
      add(`${what}: ms to the first chart`, version, await drawn(seen.page, "first"));
      add(`${what}: ms to all cards on the screen`, version, await drawn(seen.page, "screen"));
      add(`${what}: ms to all ${String(cards)} cards`, version, await drawn(seen.page, "all"));
      add(`${what}: KB of JavaScript and styles`, version, seen.bytes / 1000);
      await seen.page.close();
    }
    await context.close();
  };

  /** Returns how many queries begin from now on for cards that are not on the screen, before the last one that is. */
  const othersFirst = async (version: Version, { page, runs }: Watch) => {
    const begun = runs.length;
    const wanted = new Set((await placesOnScreen(page)).map((place) => order.get(version)?.[place] ?? ""));
    return () => {
      const since = runs.slice(begun);
      const last = since.findLastIndex((card) => wanted.has(card));
      if (last < 0) {
        throw new Error(`${version.name}: no card on the screen ran since then`);
      }
      return since.slice(0, last).filter((card) => !wanted.has(card)).length;
    };
  };

  /** Somebody opens it and goes at once to its end, while the cards at the top still load. */
  const scroll = async (version: Version, size: Size) => {
    const context = await open(browser, version, size);
    const seen = await watch(context);
    const what = `Scroll to the end at once, ${size}`;
    await seen.page.goto(address(version));
    await seen.page.getByRole("region", { name: `Card ${String(cards)}`, exact: true }).waitFor({ state: "attached" });
    await seen.page.evaluate(() => {
      window.scrollTo(0, document.documentElement.scrollHeight);
    });
    const from = await now(seen.page);
    const others = await othersFirst(version, seen);
    add(`${what}: ms to all cards on the screen`, version, (await drawn(seen.page, "screen")) - from);
    add(`${what}: queries for other cards before the last of these`, version, others());
    add(`${what}: ms to all ${String(cards)} cards`, version, (await drawn(seen.page, "all")) - from);
    add(`${what}: queries`, version, seen.runs.length);
    await context.close();
  };

  const board = async (version: Version, size: Size) => {
    const context = await open(browser, version, size);
    const seen = await watch(context);
    const { page, session } = seen;
    const what = `${String(cards)} cards, ${size}`;
    add(
      `${what}: MB of JavaScript objects, highest`,
      version,
      await seen.peakHeap(async () => {
        await page.goto(address(version));
        add(`${what}: ms to all cards on the screen`, version, await drawn(page, "screen"));
        add(`${what}: ms to all`, version, await drawn(page, "all"));
      }),
    );
    add(`${what}: ms of work of the page`, version, (await seen.metric("TaskDuration")) * 1000);
    await session.send("HeapProfiler.collectGarbage");
    add(`${what}: MB of JavaScript objects that stay`, version, (await seen.metric("JSHeapUsedSize")) / 1e6);
    const { canvases, pixels, elements } = await page.evaluate(() => {
      const all = [...document.querySelectorAll("canvas")];
      return {
        canvases: all.length,
        pixels: all.reduce((sum, { width, height }) => sum + width * height, 0),
        elements: document.querySelectorAll("*").length,
      };
    });
    add(`${what}: canvases`, version, canvases);
    add(`${what}: MB of pixels in canvases`, version, (pixels * 4) / 1e6);
    add(`${what}: elements`, version, elements);
    await context.close();
    await scroll(version, size);
  };

  const filter = async (version: Version) => {
    const context = await open(browser, version, "desktop");
    const seen = await watch(context);
    const { page } = seen;
    await page.goto(address(version));
    await drawn(page, "all");
    const field = page.getByLabel("Shift").first();
    const change = async (value: number) => {
      // Not with a click, which would scroll to the field.
      await field.evaluate((element) => {
        (element as HTMLElement).focus({ preventScroll: true });
      });
      await field.evaluate((element, next) => {
        const input = element as HTMLInputElement;
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, next);
        input.dispatchEvent(new Event("input", { bubbles: true }));
        input.form?.requestSubmit();
      }, String(value));
      await page.waitForURL((url) => url.searchParams.get("shift") === String(value));
    };
    /** Changes the filter and waits for what is on the screen, and then for everything. */
    const changed = async (what: string, act: () => Promise<unknown>) => {
      const [from, begun] = [await now(page), seen.runs.length];
      const others = await othersFirst(version, seen);
      await act();
      await page.waitForFunction(() => document.querySelector("section[aria-busy=true]") !== null);
      add(`${what}: ms to all cards on the screen`, version, (await drawn(page, "screen")) - from);
      add(`${what}: ms to all ${String(cards)} cards`, version, (await drawn(page, "all")) - from);
      if (new Set(seen.runs.slice(begun)).size !== cards) {
        throw new Error(`${version.name}: not every card ran again`);
      }
      return others();
    };
    await changed("Change a filter at the top", () => change(1));
    await page.evaluate(() => {
      window.scrollTo(0, document.documentElement.scrollHeight);
    });
    add(
      "Change a filter at the end: queries for other cards before the last on the screen",
      version,
      await changed("Change a filter at the end", () => change(2)),
    );
    await page.evaluate(() => {
      window.scrollTo(0, 0);
    });

    const [before, runs] = [queries(), seen.runs.length];
    const what = `${String(changes)} quick changes`;
    await changed(what, async () => {
      for (let value = 1; value <= changes; value++) {
        await change(10 + value);
        await new Promise((resolve) => {
          setTimeout(resolve, value < changes ? pause : 0);
        });
      }
    });
    await new Promise((resolve) => {
      setTimeout(resolve, 300);
    }); // PostgreSQL writes its log a moment later.
    const after = queries();
    add(`${what}: requests`, version, seen.runs.length - runs);
    add(`${what}: queries that PostgreSQL began`, version, after.begun - before.begun);
    add(`${what}: queries that PostgreSQL stopped before their end`, version, after.cancelled - before.cancelled);
    add(
      `${what}: old queries that ran to their end`,
      version,
      after.begun - before.begun - (after.cancelled - before.cancelled) - cards,
    );
    const shown = await page
      .getByRole("region", { name: "Card 4", exact: true })
      .getByRole("gridcell", { name: String(10 + changes), exact: true })
      .count();
    if (shown === 0) {
      throw new Error(`${version.name}: the last value of the filter is not shown`);
    }
    await context.close();
  };

  const result = async (version: Version) => {
    const context = await open(browser, version, "desktop");
    for (const [kind, id, mark] of [
      ["table", content(version).table, "[role=gridcell]"],
      ["chart", content(version).chart, "canvas"],
    ] as const) {
      const seen = await watch(context);
      const what = `${String(manyRows)} rows as a ${kind}`;
      add(
        `${what}: MB of JavaScript objects, highest`,
        version,
        await seen.peakHeap(async () => {
          await seen.page.goto(`${version.url}/questions/${id}`);
          const handle = await seen.page.waitForFunction(
            (selector) => document.querySelector(selector) !== null && performance.now(),
            mark,
            { polling: "raf", timeout: 60_000 },
          );
          add(`${what}: ms until it is drawn`, version, Number(await handle.jsonValue()));
        }),
      );
      add(`${what}: elements`, version, await seen.page.evaluate(() => document.querySelectorAll("*").length));
      await seen.page.close();
    }
    await context.close();
  };

  /** The same each time, so once is enough. */
  const routes = async (version: Version) => {
    const { dashboard, table, chart } = content(version);
    const paths = {
      "the questions": "/questions",
      "the dashboards": "/dashboards",
      "a dashboard": `/dashboards/${dashboard}`,
      "its editor": `/dashboards/${dashboard}/edit`,
      "a question with a table": `/questions/${table}`,
      "a question with a chart": `/questions/${chart}`,
      "the settings": "/settings",
    };
    for (const [name, path] of Object.entries(paths)) {
      const context = await open(browser, version, "desktop");
      const seen = await watch(context);
      await seen.page.goto(version.url + path, { waitUntil: "networkidle" });
      add(`Open ${name} first: KB of JavaScript and styles`, version, seen.bytes / 1000);
      await context.close();
    }
  };

  const all: Record<string, (version: Version) => Promise<void>> = {
    routes,
    start: (version) => start(version),
    board: async (version) => {
      await board(version, "desktop");
      await board(version, "phone");
    },
    filter,
    result,
    slow: (version) => start(version, true),
  };
  try {
    for (const part of browserParts.filter((name) => parts.includes(name))) {
      for (let round = 0; round < (part === "routes" ? 1 : repeats); round++) {
        for (const version of round % 2 === 0 ? versions : [...versions].reverse()) {
          await all[part]?.(version);
        }
      }
    }
  } finally {
    await browser.close();
  }
  for (const [what, found] of values) {
    for (const version of versions) {
      note(what, version, found.get(version) ?? []);
    }
  }
}
