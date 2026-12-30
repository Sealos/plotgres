import type { ApiClient } from "../api/client";
import { createApiClient } from "../api/client";
import type { Question } from "../api/types";
import { topFolder } from "../app/folders";
import { tableVisualization } from "../questions/visualization";
import type { Session } from "../session/session";

/** An NDJSON answer that ends, or stays open if `open` is true. */
export function ndjson(lines: readonly unknown[], open = false): Response {
  const text = lines.map((line) => `${JSON.stringify(line)}\n`).join("");
  return new Response(
    new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(text));
        if (!open) {
          controller.close();
        }
      },
    }),
  );
}

export const columnsLine = (...columns: [name: string, type: string][]) => ({
  execution_id: "1",
  columns: columns.map(([name, type]) => ({ name, type })),
});
/** The first line for a saved question or a card. */
export const sourceLine = (question_version: number, connection_id = "c1") => ({ connection_id, question_version });
/** What the server says while there are no rows. */
export const stateLine = (state: "waiting_for_own" | "waiting_for_others" | "running") => ({
  execution_id: "1",
  state,
});
export const lastLine = { row_count: 1, duration_ms: 12, truncated: false };

export const testClient = (): ApiClient => createApiClient({ onSignedOut: () => undefined });

export const testSession = (changes: Partial<Session> = {}): Session => ({
  user: { id: "u1", name: "Ada", email: "ada@example.com", role: "editor" },
  api: testClient(),
  renewals: 0,
  ended: false,
  signOut: () => Promise.resolve(),
  beginLook: () => Promise.resolve(),
  endLook: () => Promise.resolve(),
  userChanged: () => undefined,
  ...changes,
});

export const testQuestion = (changes: Partial<Question> = {}): Question => ({
  id: "q1",
  name: "Orders",
  description: "",
  connection: { id: "c1", name: "Shop" },
  access: "sql",
  kind: "sql",
  sql: "select 1 as n",
  parameters: [],
  visualization: tableVisualization,
  version: 3,
  created_by: { id: "u1", name: "Ada" },
  folder_id: topFolder,
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
  ...changes,
});
