// Measures a running Plotgres, to compare the packages with the program. docs/adr/0064-in-a-node-process.md has results.
//
// usage: node node/test/measure.ts ADDRESS PIDS TOKEN HOST PORT
//
// PIDS are the numbers of the processes whose memory counts, such as 12,34: the application, and its program of Plotgres.
// It needs a new Plotgres, whose log has the TOKEN, and a PostgreSQL at HOST and PORT with the table that this makes:
//   CREATE TABLE orders AS SELECT i AS id, now() - i * interval '1 minute' AS ordered_at, (array['DE','FR','IT','ES'])[1 + i % 4] AS country,
//     (i % 1000)::numeric(10,2) AS total, 'customer ' || i AS customer, i % 7 AS quantity, md5(i::text) AS note, i % 2 = 0 AS paid
//     FROM generate_series(1, 200000) i; ALTER TABLE orders ADD PRIMARY KEY (id);
//   CREATE ROLE reader LOGIN PASSWORD 'reader'; GRANT SELECT ON orders TO reader;
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";

const [address = "", pids = "", token = "", host = "", port = ""] = process.argv.slice(2);
const person = { email: "ada@example.com", password: "made-up password" };
let cookie = "";

async function call(method: string, path: string, body?: object): Promise<{ text: string; response: Response }> {
  const response = await fetch(address + path, {
    method,
    headers: { Cookie: cookie, "Content-Type": "application/json" },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const text = await response.text();
  if (!response.ok) {
    throw new Error(`${path} answers ${String(response.status)}: ${text.slice(0, 300)}`);
  }
  return { text, response };
}
async function time(work: () => Promise<unknown>): Promise<number> {
  const start = performance.now();
  await work();
  return performance.now() - start;
}
const median = (values: number[]) => values.sort((a, b) => a - b)[values.length >> 1] ?? 0;
const memoryOf = (pid: string) =>
  Math.round(
    (process.platform === "linux"
      ? Number(/VmRSS:\s+(\d+)/.exec(readFileSync(`/proc/${pid}/status`, "utf8"))?.[1])
      : Number(execFileSync("ps", ["-o", "rss=", "-p", pid]).toString())) / 1000,
  );

const memory = (when: string) =>
  Object.fromEntries(
    pids
      .split(",")
      .map((pid, index) => [`memory ${when}, ${index === 0 ? "first" : "second"} process, MB`, memoryOf(pid)]),
  );

const result: Record<string, number> = memory("at the start");
await call("POST", "/api/setup", { token, name: "Ada", ...person });
result["sign-in, ms"] = median([
  await time(() => call("POST", "/api/session", person)),
  await time(() => call("POST", "/api/session", person)),
  await time(async () => {
    const { response } = await call("POST", "/api/session", person);
    cookie = response.headers.getSetCookie()[0]?.split(";")[0] ?? "";
  }),
]);
const { id } = JSON.parse(
  (
    await call("POST", "/api/connections", {
      name: "Shop",
      host,
      port: Number(port),
      database: "shop",
      username: "reader",
      password: "reader",
      tls_mode: "disable",
      ca_certificate: "",
      max_connections: 10,
      statement_timeout_seconds: 60,
      row_limit: 100_000,
      byte_limit_megabytes: 50,
      time_zone: "UTC",
      default_access: "sql",
      expose_user_identity: false,
    })
  ).text,
) as { id: string };

let count = 0; // So that no two queries are the same, which would share a result.
async function run(sql: string) {
  const { text } = await call("POST", `/api/connections/${id}/run`, { sql: `${sql} /* ${String(++count)} */` });
  if (!text.trimEnd().split("\n").at(-1)?.includes('"row_count"') || text.includes('"error":{')) {
    throw new Error(text.slice(-300));
  }
}
async function several(times: number, sql: string): Promise<number> {
  const values: number[] = [];
  for (let i = 0; i < times; i++) {
    values.push(await time(() => run(sql)));
  }
  return median(values);
}
const small = "SELECT country, count(*) FROM orders WHERE id < 1000 GROUP BY 1";
await several(20, small);
result["small chart, ms"] = await several(50, small);
result["2,000 rows, ms"] = await several(20, "SELECT * FROM orders LIMIT 2000");
result["50,000 rows, ms"] = await several(10, "SELECT * FROM orders LIMIT 50000");
const end = performance.now() + 8000;
const before = count;
await Promise.all(
  Array.from({ length: 6 }, async () => {
    while (performance.now() < end) {
      await run(small);
    }
  }),
);
result["queries a second, six at a time"] = (count - before) / 8;
Object.assign(result, memory("at the end"));
console.log(
  JSON.stringify(
    Object.fromEntries(Object.entries(result).map(([name, value]) => [name, Math.round(value * 10) / 10])),
  ),
);
