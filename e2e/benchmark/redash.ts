import { setTimeout } from "node:timers/promises";

import { images } from "./images.ts";
import {
  cookieOf,
  docker,
  password,
  prefix,
  Product,
  productUrl,
  receive,
  type Container,
  type Machine,
  type Person,
} from "./stack.ts";

const email = "admin@example.com";

/** How often its web app asks whether a query has ended: see fetchDataFromJob in client/app/services/query-result.js of Redash. */
const patience = 1000;

const environment = {
  REDASH_DATABASE_URL: `postgresql://postgres:made-up@${Product.databaseHost("redash")}/app`,
  REDASH_REDIS_URL: `redis://${prefix}-redash-queue:6379/0`,
  REDASH_COOKIE_SECRET: "made-up",
  REDASH_SECRET_KEY: "made-up",
  // The database with the data has a private address here.
  REDASH_ENFORCE_PRIVATE_IP_BLOCK: "false",
};

/** The containers of data/compose.yaml in github.com/getredash/setup, which its documentation points to, without nginx. */
const recommended = [
  ["server", "server", { REDASH_WEB_WORKERS: "4" }],
  ["scheduler", "scheduler", {}],
  ["scheduled-worker", "worker", { QUEUES: "scheduled_queries,schemas", WORKERS_COUNT: "1" }],
  ["adhoc-worker", "worker", { QUEUES: "queries", WORKERS_COUNT: "2" }],
  ["worker", "worker", { QUEUES: "periodic,emails,default", WORKERS_COUNT: "1" }],
] as const;
/** They need more than 1 GB. This is the least that still does all of the work. */
const least = [
  ["server", "server", { REDASH_WEB_WORKERS: "1" }],
  ["scheduler", "scheduler", {}],
  ["worker", "worker", { QUEUES: "queries,scheduled_queries,schemas,periodic,emails,default", WORKERS_COUNT: "1" }],
] as const;

export class Redash extends Product {
  /** Its web app asks for all at once, and a browser sends six requests at a time to one host. */
  readonly cardsAtOnce = 6;
  private source = 0;

  constructor(machine: Machine) {
    super("redash", images.redash, machine, [
      { name: "queue", role: "queue", image: images.redis },
      ...(machine.isSmall ? least : recommended).map(([name, command, more]): Container => ({
        name,
        role: "application",
        image: images.redash,
        command: [command],
        environment: { ...environment, ...more },
        options: name === "server" ? ["--publish", `127.0.0.1:${new URL(productUrl).port}:5000`] : [],
      })),
    ]);
  }

  override async prepare() {
    const server = this.containers.find(({ name }) => name === "server");
    if (server !== undefined) {
      await docker(
        "run",
        "--rm",
        ...this.arguments({ ...server, options: ["--name", `${prefix}-redash-tables`] }),
        "create_db",
      );
    }
  }

  async isReady() {
    return (await fetch(`${productUrl}/ping`)).ok;
  }

  async setUp(people: number, cards: readonly { name: string; sql: string }[]) {
    await this.form("/setup", { name: "Ada Admin", email, password, org_name: "Shop" });
    for (let n = 0; n < people; n++) {
      this.people.push({ Cookie: cookieOf(await this.form("/login", { email, password })) });
    }
    const [administrator = {}] = this.people;
    ({ id: this.source } = await this.read<{ id: number }>(administrator, "POST", "/api/data_sources", {
      name: "Shop",
      type: "pg",
      options: { host: `${prefix}-data`, port: 5432, dbname: "shop", user: "reader", password: "reader" },
    }));
    const { id: dashboard } = await this.read<{ id: number }>(administrator, "POST", "/api/dashboards", {
      name: "Shop",
    });
    for (const [index, { name, sql }] of cards.entries()) {
      const { id } = await this.read<{ id: number }>(administrator, "POST", "/api/queries", {
        name,
        query: sql,
        data_source_id: this.source,
        options: { parameters: [], apply_auto_limit: false },
        schedule: null,
      });
      await this.send(administrator, "POST", `/api/queries/${String(id)}`, { is_draft: false });
      const { visualizations } = await this.read<{ visualizations: { id: number }[] }>(
        administrator,
        "GET",
        `/api/queries/${String(id)}`,
      );
      await this.send(administrator, "POST", "/api/widgets", {
        dashboard_id: dashboard,
        visualization_id: visualizations[0]?.id,
        text: "",
        width: 1,
        options: {
          isHidden: false,
          parameterMappings: {},
          position: { col: 3 * (index % 2), row: 8 * Math.floor(index / 2), sizeX: 3, sizeY: 8 },
        },
      });
    }
    await this.send(administrator, "POST", `/api/dashboards/${String(dashboard)}`, { is_draft: false });
    this.dashboard = `/api/dashboards/${String(dashboard)}`;
  }

  private dashboard = "";

  /** With new results, as after "Refresh". Without that, Redash would show the stored ones of any age and ask no database. */
  async openDashboard(person: Person) {
    const { widgets } = await this.read<{ widgets: { visualization: { query: { id: number } } }[] }>(
      person,
      "GET",
      this.dashboard,
    );
    return widgets.map(
      ({
        visualization: {
          query: { id },
        },
      }) =>
        async () => {
          const result = await this.run(person, `/api/queries/${String(id)}/results`, {
            id,
            parameters: {},
            apply_auto_limit: false,
            max_age: 0,
          });
          await (
            await this.send(person, "GET", `/api/queries/${String(id)}/results/${String(result)}.json`)
          ).arrayBuffer();
        },
    );
  }

  async ask(person: Person, sql: string) {
    const result = await this.run(person, "/api/query_results", this.query(sql));
    await (await this.send(person, "GET", `/api/query_results/${String(result)}`)).arrayBuffer();
  }

  /** It has no download without a stored result, so the query runs first, and then the file is made from what was stored. */
  async download(person: Person, sql: string) {
    const started = performance.now();
    const result = await this.run(person, "/api/query_results", this.query(sql));
    return receive(await this.send(person, "GET", `/api/query_results/${String(result)}.csv`), started);
  }

  private query(sql: string) {
    return { query: sql, data_source_id: this.source, parameters: {}, apply_auto_limit: false, max_age: 0 };
  }

  /** Runs a query, waits as the web app does and returns the number of its result. */
  private async run(person: Person, path: string, body: object): Promise<number> {
    let { job } = await this.read<{ job: { id: string; status: number; error?: string; result?: number } }>(
      person,
      "POST",
      path,
      body,
    );
    for (const deadline = performance.now() + 120_000; job.status < 3 && performance.now() < deadline;) {
      ({ job } = await this.read<{ job: typeof job }>(person, "GET", `/api/jobs/${job.id}`));
      if (job.status < 3) {
        await setTimeout(patience);
      }
    }
    if (job.status !== 3 || job.result === undefined) {
      throw new Error(`redash: ${path}: status ${String(job.status)} ${job.error ?? ""}`);
    }
    return job.result;
  }

  private async form(path: string, fields: Record<string, string>): Promise<Response> {
    const response = await fetch(productUrl + path, {
      method: "POST",
      body: new URLSearchParams(fields),
      redirect: "manual",
    });
    if (response.status !== 302) {
      throw new Error(`redash: POST ${path}: ${String(response.status)}`);
    }
    return response;
  }
}
