import { randomUUID } from "node:crypto";

import type { APIRequestContext } from "@playwright/test";

import { sample, type Account, type Role } from "./environment.ts";

export type Level = "none" | "view" | "explore" | "sql";

/** A name that no other test has. */
export const unique = (name: string) => `${name} ${randomUUID().slice(0, 8)}`;

interface Named {
  id: string;
  name: string;
}

export interface CardOptions {
  question?: Named;
  body?: string;
  title?: string;
  /** The name of its tab. */
  tab?: string;
  x?: number;
  y?: number;
  width?: number;
  height?: number;
  mappings?: readonly { parameter: string; filter: string }[];
  /** What a click on a part of it does. */
  click?: object;
}

/** Prepares what a test needs through the API, so that it does not depend on other tests. */
export class Library {
  private readonly request: APIRequestContext;

  constructor(request: APIRequestContext) {
    this.request = request;
  }

  async send<Answer>(method: string, path: string, data: unknown = {}): Promise<Answer> {
    const response = await this.request.fetch(path, { method, ...(method === "GET" ? {} : { data }) });
    if (!response.ok()) {
      throw new Error(`${method} ${path}: ${String(response.status())} ${await response.text()}`);
    }
    return (response.status() === 204 ? undefined : await response.json()) as Answer;
  }

  /** The sample database, with a role that can only read. */
  connection(changes: object = {}): Promise<Named> {
    return this.send("POST", "/api/connections", {
      name: unique("Shop"),
      host: sample.host,
      port: sample.port,
      database: sample.database,
      username: sample.reader.user,
      password: sample.reader.password,
      tls_mode: "require",
      ca_certificate: "",
      max_connections: 10,
      statement_timeout_seconds: 60,
      row_limit: 200_000,
      byte_limit_megabytes: 200,
      time_zone: "UTC",
      default_access: "view",
      expose_user_identity: false,
      ...changes,
    });
  }

  question(connection: Named, sql: string, changes: object = {}): Promise<Named> {
    return this.send("POST", "/api/questions", {
      connection_id: connection.id,
      name: unique("Question"),
      description: "",
      kind: "sql",
      sql,
      parameters: [],
      visualization: { type: "table" },
      ...changes,
    });
  }

  /** A question that is built instead of written. */
  built(connection: Named, definition: object, changes: object = {}): Promise<Named> {
    return this.send("POST", "/api/questions", {
      connection_id: connection.id,
      name: unique("Question"),
      description: "",
      kind: "builder",
      definition,
      parameters: [],
      visualization: { type: "table" },
      ...changes,
    });
  }

  /** The result of SQL as a CSV file. */
  async export(connection: { id: string }, sql: string): Promise<string> {
    const response = await this.request.post(`/api/connections/${connection.id}/export`, { data: { sql } });
    if (!response.ok()) {
      throw new Error(`export: ${String(response.status())} ${await response.text()}`);
    }
    return response.text();
  }

  dashboard(
    cards: readonly CardOptions[],
    changes: object = {},
  ): Promise<Named & Record<"filters" | "cards", readonly { id: string }[]>> {
    return this.send("POST", "/api/dashboards", {
      name: unique("Dashboard"),
      description: "",
      ...changes,
      cards: cards.map(({ question, body, title = "", tab, x = 0, y = 0, width = 6, height = 4, mappings, click }) => ({
        title,
        x,
        y,
        width,
        height,
        ...(tab === undefined ? {} : { tab }),
        ...(question === undefined
          ? { kind: "text", body }
          : {
              kind: "question",
              question_id: question.id,
              ...(mappings === undefined ? {} : { mappings }),
              ...(click === undefined ? {} : { click }),
            }),
      })),
    });
  }

  /** Also from the archive. */
  async deleteForGood(kind: "question" | "dashboard", { id }: { id: string }) {
    await this.send("DELETE", `/api/${kind}s/${id}`);
    await this.send("POST", "/api/library/delete", { items: [{ kind, id }] });
  }

  /** A person of their own, for a test that changes what they may do. */
  async user(role: Role): Promise<Account & { id: string }> {
    const account = { name: unique("Person"), email: `${randomUUID()}@example.com`, password: "made-up password" };
    const { id } = await this.send<{ id: string }>("POST", "/api/users", { ...account, role });
    return { ...account, id };
  }

  async grant(connection: Named, user: { id: string }, access: Level) {
    await this.send("PUT", `/api/connections/${connection.id}/grants/${user.id}`, { access });
  }
}

/**
 * The address of a list, searched for a name. All tests share one Plotgres, and a list shows only the first 200 of what they made,
 * so without the search an item can be missing.
 */
export const listed = (list: "questions" | "dashboards" | "library", name: string) =>
  `/${list}?search=${encodeURIComponent(name)}`;

/** The settings of a chart in a saved question. */
export const chart = (type: string, x: string, ...columns: string[]) => ({
  visualization: { type, x_column: x, show_legend: true, series: columns.map((column) => ({ column, label: "" })) },
});
