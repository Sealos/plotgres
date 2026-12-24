// A Metabase that gives the answers of a real one, which `make import-examples` recorded.
import { createHash, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

const key = "made-up-import-key";

export async function startRecordedMetabase() {
  const answers = JSON.parse(await readFile(new URL("../internal/importing/testdata/metabase-66.json", import.meta.url), "utf8")) as Record<string, unknown>;
  // Another installation each time, so that a test which is repeated starts anew.
  answers["/api/session/properties"] = { ...answers["/api/session/properties"] as object, "site-uuid": randomUUID() };
  const server = createServer((request, response) => {
    const parts: Buffer[] = [];
    request.on("data", (part: Buffer) => { parts.push(part); });
    request.on("end", () => {
      const path = request.url ?? "";
      const name = request.method === "GET" ? path : `${request.method ?? ""} ${path} ${createHash("sha256").update(Buffer.concat(parts)).digest("hex").slice(0, 12)}`;
      const answer = answers[name];
      const status = request.headers["x-api-key"] !== key ? 401 : answer === undefined ? 404 : 200;
      response.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(status === 200 ? answer : {}));
    });
  });
  // The server of Plotgres is in a container, so it does not reach an address of only this machine.
  await new Promise<void>((resolve) => { server.listen(0, () => { resolve(); }); });
  return {
    key,
    /** compose.e2e.yaml has the name. */
    address: `http://application.localhost:${String((server.address() as AddressInfo).port)}`,
    stop: () => new Promise<void>((resolve) => {
      server.closeAllConnections();
      server.close(() => { resolve(); });
    }),
  };
}
