import { images } from "./images.ts";
import { password, prefix, Product, productUrl, receive, until, type Machine, type Person } from "./stack.ts";

const email = "admin@example.com";

/**
 * As in its documentation, "Running Metabase on Docker", for production: one container, with PostgreSQL for its own
 * data. The heap is as its page about memory says, 2 GB of 4. For the small machine it
 * recommends nothing. With 512 MB it did not start there, with 300 MB it crashed, and 400 MB went furthest.
 */
export class Metabase extends Product {
  /** See HTTP1_CONCURRENT_CARD_FETCH_LIMIT in frontend/src/metabase/dashboard/actions/data-fetching.ts of Metabase. */
  readonly cardsAtOnce = 5;
  private database = 0;
  private dashboard = 0;

  constructor(machine: Machine) {
    super("metabase", images.metabase, machine, [
      {
        name: "metabase",
        role: "application",
        image: images.metabase,
        options: ["--publish", `127.0.0.1:${new URL(productUrl).port}:3000`],
        environment: {
          MB_DB_TYPE: "postgres",
          MB_DB_DBNAME: "app",
          MB_DB_PORT: "5432",
          MB_DB_USER: "postgres",
          MB_DB_PASS: "made-up",
          MB_DB_HOST: Product.databaseHost("metabase"),
          JAVA_OPTS: machine.isSmall ? "-Xmx400m" : "-Xmx2g",
          // It should ask nobody on the internet while it is measured, and have only our data.
          MB_ANON_TRACKING_ENABLED: "false",
          MB_CHECK_FOR_UPDATES: "false",
          MB_LOAD_SAMPLE_CONTENT: "false",
        },
      },
    ]);
  }

  async isReady() {
    return (await fetch(`${productUrl}/api/health`)).ok;
  }

  async setUp(people: number, cards: readonly { name: string; sql: string }[]) {
    const { "setup-token": token } = await this.read<{ "setup-token": string }>({}, "GET", "/api/session/properties");
    await this.send({}, "POST", "/api/setup", {
      token,
      user: { email, password, first_name: "Ada", last_name: "Admin", site_name: "Shop" },
      prefs: { site_name: "Shop", allow_tracking: false },
    });
    for (let n = 0; n < people; n++) {
      const { id } = await this.read<{ id: string }>({}, "POST", "/api/session", { username: email, password });
      this.people.push({ "X-Metabase-Session": id });
    }
    const [administrator = {}] = this.people;
    ({ id: this.database } = await this.read<{ id: number }>(administrator, "POST", "/api/database", {
      engine: "postgres",
      name: "Shop",
      details: {
        host: `${prefix}-data`,
        port: 5432,
        dbname: "shop",
        user: "reader",
        password: "reader",
        ssl: false,
        "schema-filters-type": "all",
      },
    }));
    await until(
      "The first look of Metabase at the database",
      async () =>
        (
          await this.read<{ initial_sync_status: string }>(
            administrator,
            "GET",
            `/api/database/${String(this.database)}`,
          )
        ).initial_sync_status === "complete",
    );
    const ids: number[] = [];
    for (const { name, sql } of cards) {
      ids.push(
        (
          await this.read<{ id: number }>(administrator, "POST", "/api/card", {
            name,
            display: "table",
            dataset_query: this.native(sql),
            visualization_settings: {},
          })
        ).id,
      );
    }
    ({ id: this.dashboard } = await this.read<{ id: number }>(administrator, "POST", "/api/dashboard", {
      name: "Shop",
    }));
    await this.send(administrator, "PUT", `/api/dashboard/${String(this.dashboard)}`, {
      dashcards: ids.map((id, index) => ({
        id: -1 - index,
        card_id: id,
        row: 4 * Math.floor(index / 2),
        col: 12 * (index % 2),
        size_x: 12,
        size_y: 4,
        parameter_mappings: [],
        visualization_settings: {},
      })),
    });
  }

  async openDashboard(person: Person) {
    const path = `/api/dashboard/${String(this.dashboard)}`;
    const [{ dashcards }] = await Promise.all([
      this.read<{ dashcards: { id: number; card_id: number }[] }>(person, "GET", path),
      this.read<object>(person, "GET", `${path}/query_metadata`),
    ]);
    return dashcards.map(
      ({ id, card_id: card }) =>
        () =>
          this.result(person, `${path}/dashcard/${String(id)}/card/${String(card)}/query`, { parameters: [] }),
    );
  }

  ask(person: Person, sql: string) {
    return this.result(person, "/api/dataset", this.native(sql));
  }

  async download(person: Person, sql: string) {
    const started = performance.now();
    return receive(
      await this.send(person, "POST", "/api/dataset/csv", { query: this.native(sql), format_rows: false }),
      started,
    );
  }

  private native(sql: string) {
    return { database: this.database, type: "native", native: { query: sql, "template-tags": {} } };
  }

  private async result(person: Person, path: string, body: object) {
    const { status, error } = await this.read<{ status: string; error?: string }>(person, "POST", path, body);
    if (status !== "completed") {
      throw new Error(`metabase: ${path}: ${status} ${error ?? ""}`);
    }
  }
}
