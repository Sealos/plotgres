/* The questions and dashboards of docs/chart-examples.md, from the files that the document is about. */
import { dashboards, folder, questions } from "virtual:chart-examples";

import type { Call } from "./example";

type Request = (method: string, path: string, body: object) => Promise<{ id: string }>;

/**
 * Adds them to the shop. An installation does it with `plotgres apply`, which takes three times as long, because it looks first and
 * writes afterwards. A test of the server applies the same files.
 */
export async function addChartExamples(request: Request, connectionId: string) {
  const { id: folderId } = await request("POST", "/api/folders", { name: folder.name });
  const place = { folder_id: folderId, description: "" };
  const ids = new Map<string, string>();
  for (const { id, ...question } of questions) {
    const made = await request("POST", "/api/questions", {
      ...place, connection_id: connectionId, kind: question.sql === undefined ? "builder" : "sql", parameters: [], ...question,
    });
    ids.set(id, made.id);
  }
  for (const { name, description, filters = [], cards } of dashboards) {
    await request("POST", "/api/dashboards", {
      ...place, name, description, refresh_seconds: null,
      filters: filters.map((filter) => ({ ...filter, ...(filter.choices && { choices: { ...filter.choices, connection_id: connectionId } }) })),
      cards: cards.map(({ question, parameters = {}, x, y, width, height }) => ({
        x, y, width, height, kind: "question", title: "", question_id: ids.get(question),
        mappings: Object.entries(parameters).map(([parameter, filter]) => ({ parameter, filter })),
      })),
    });
  }
}

/** The page of an example by the identifier in its file, unless the visitor renamed or deleted it. */
export async function findChartExample(call: Call, wanted: string): Promise<string | undefined> {
  for (const [kind, examples] of Object.entries({ dashboards, questions })) {
    const name = examples.find(({ id }) => id === wanted)?.name;
    if (name !== undefined) {
      const lists = (await call("GET", `/api/${kind}`)).body as Record<string, { id: string; name: string }[] | undefined>;
      const found = lists[kind]?.find((item) => item.name === name);
      return found && `${kind}/${found.id}`;
    }
  }
  return undefined;
}
