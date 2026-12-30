import { randomBytes } from "node:crypto";

import { cookieOf, password, prefix, Product, productUrl, receive, type Machine, type Person } from "./stack.ts";

/** As in docs/installation.md: one container and PostgreSQL. */
export class Plotgres extends Product {
  /** See parallelCards in web/src/dashboards/useCardRuns.ts. */
  readonly cardsAtOnce = 3;
  private connection = "";
  private dashboard = "";

  constructor(name: string, image: string, machine: Machine) {
    const database = `postgres://postgres:made-up@${Product.databaseHost(name)}/app?sslmode=disable`;
    super(name, image, machine, [
      {
        name: "plotgres",
        role: "application",
        image,
        options: ["--publish", `127.0.0.1:${new URL(productUrl).port}:8080`],
        // Up to 0.7.0 it was DATABASE_URL.
        environment: {
          PLOTGRES_DATABASE_URL: database,
          DATABASE_URL: database,
          PLOTGRES_ENCRYPTION_KEY: randomBytes(32).toString("base64"),
          PLOTGRES_PUBLIC_URL: productUrl,
        },
      },
    ]);
  }

  async isReady() {
    return (await fetch(`${productUrl}/readyz`)).ok;
  }

  async setUp(people: number, cards: readonly { name: string; sql: string }[]) {
    const token = /"setup_token":"([^"]+)"/.exec(await this.logs(1000))?.[1];
    const administrator = {
      Cookie: cookieOf(
        await this.send({}, "POST", "/api/setup", { token, name: "Ada Admin", email: "admin@example.com", password }),
      ),
    };
    for (let n = 0; n < people; n++) {
      const email = `person${String(n)}@example.com`;
      await this.send(administrator, "POST", "/api/users", {
        name: `Person ${String(n)}`,
        email,
        password,
        role: "editor",
      });
      this.people.push({ Cookie: cookieOf(await this.send({}, "POST", "/api/session", { email, password })) });
    }
    ({ id: this.connection } = await this.read<{ id: string }>(administrator, "POST", "/api/connections", {
      name: "Shop",
      host: `${prefix}-data`,
      port: 5432,
      database: "shop",
      username: "reader",
      password: "reader",
      tls_mode: "disable",
      ca_certificate: "",
      max_connections: 10,
      statement_timeout_seconds: 60,
      row_limit: 10_000,
      byte_limit_megabytes: 50,
      time_zone: "UTC",
      default_access: "sql",
      expose_user_identity: false,
    }));
    const questions: string[] = [];
    for (const { name, sql } of cards) {
      questions.push(
        (
          await this.read<{ id: string }>(administrator, "POST", "/api/questions", {
            connection_id: this.connection,
            name,
            description: "",
            kind: "sql",
            sql,
            parameters: [],
            visualization: { type: "table" },
          })
        ).id,
      );
    }
    ({ id: this.dashboard } = await this.read<{ id: string }>(administrator, "POST", "/api/dashboards", {
      name: "Shop",
      description: "",
      cards: questions.map((id, index) => ({
        kind: "question",
        question_id: id,
        title: "",
        x: 6 * (index % 2),
        y: 4 * Math.floor(index / 2),
        width: 6,
        height: 4,
      })),
    }));
  }

  async openDashboard(person: Person) {
    const { version, cards } = await this.read<{ version: number; cards: { id: string }[] }>(
      person,
      "GET",
      `/api/dashboards/${this.dashboard}`,
    );
    return cards.map(
      ({ id }) =>
        () =>
          this.result(person, `/api/dashboards/${this.dashboard}/cards/${id}/run`, { version }),
    );
  }

  ask(person: Person, sql: string) {
    return this.result(person, `/api/connections/${this.connection}/run`, { sql });
  }

  async download(person: Person, sql: string) {
    const started = performance.now();
    return receive(await this.send(person, "POST", `/api/connections/${this.connection}/export`, { sql }), started);
  }

  /** The rows come first, and the last line says whether all went well. */
  private async result(person: Person, path: string, body: object) {
    const last = (await (await this.send(person, "POST", path, body)).text()).trimEnd().split("\n").at(-1) ?? "";
    if (last.includes('"error":{') || !last.includes('"row_count"')) {
      throw new Error(`${this.name}: ${path}: ${last.slice(0, 300)}`);
    }
  }
}
