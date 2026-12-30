import { PGlite } from "@electric-sql/pglite";
import { file_fdw } from "@electric-sql/pglite/contrib/file_fdw";
import { afterAll, beforeAll, expect, test } from "vitest";

import { type ErrorFields, explain, join, mount } from "./bridge";
import shopSql from "./shop.sql?raw";
import { support } from "./support";

let reader: PGlite;
let source: PGlite;
const errors: ErrorFields[] = [];
let files = 0;

beforeAll(async () => {
  reader = await PGlite.create({ extensions: { file_fdw } });
  source = await PGlite.create();
  await reader.exec("CREATE EXTENSION file_fdw; CREATE SERVER other FOREIGN DATA WRAPPER file_fdw");
});
afterAll(async () => {
  await Promise.all([reader.close(), source.close()]);
});

/** Shows an answer of `source` as a table of `reader`. */
async function link(name: string, columns: string, query: string) {
  const path = `/other/${String(++files)}`;
  mount(reader, path, source, query, (fields) => {
    errors.push(fields);
  });
  await reader.exec(`CREATE FOREIGN TABLE ${name} (${columns}) SERVER other OPTIONS (filename '${path}')`);
}

const rowsOf = async (database: PGlite, sql: string) => (await database.query(sql)).rows;

test("values arrive exactly, whatever the sessions are set to", async () => {
  const columns =
    'id int, words text, code "char", amount numeric, ratio float8, at timestamptz, day date, clock timetz, span interval, bytes bytea, list text[], document jsonb, yes boolean';
  await source.exec(`CREATE TABLE exact (${columns});
    INSERT INTO exact VALUES
      (1, E'tab\\t line\\n return\\r back\\\\slash \\\\N \\\\. "quotes" '' , ; ü 漢字 🍵', 'x', 12345678901234567890.123456789, 0.1 + 0.2::float8,
        '2026-03-29 01:30:00.123456+00', '2026-01-02', '10:00:00+05:30', '-1 year 2 days -03:04:05.6', '\\x00ff5c', ARRAY['a,b', NULL, '', 'NULL'], '{"a": "\\\\n"}', true),
      (2, '', '', 'NaN', '-Infinity', 'infinity', '0044-03-15 BC', '00:00:00-12', '0', '', '{}', 'null', false),
      (3, '\\N', NULL, NULL, NULL, '1890-01-01 00:00:00+00', NULL, NULL, NULL, NULL, NULL, NULL, NULL),
      (4, NULL, NULL, 'Infinity', 'NaN', '-infinity', '9999-12-31', NULL, NULL, NULL, NULL, NULL, NULL)`);
  await link("exact", columns, "SELECT * FROM exact");
  await source.exec(
    "SET datestyle = 'SQL, DMY'; SET timezone = 'Asia/Kolkata'; SET intervalstyle = 'sql_standard'; SET extra_float_digits = -5; SET bytea_output = 'escape'",
  );
  await reader.exec("SET datestyle = 'German'; SET timezone = 'America/New_York'");
  const text = "SELECT to_json(e)::text AS row FROM exact e ORDER BY id";
  const received = await rowsOf(reader, text);
  // The same settings on both sides, to compare what is stored and not how it is shown.
  await source.exec("RESET ALL; SET datestyle = 'German'; SET timezone = 'America/New_York'");
  expect(received).toEqual(await rowsOf(source, text));
  expect(received).toHaveLength(4);
  await Promise.all([source.exec("RESET ALL"), reader.exec("RESET ALL")]);
});

test("a session keeps its settings when the other database reads from it", async () => {
  await source.exec("CREATE TABLE one AS SELECT now() AS at; SET datestyle = 'SQL, DMY'; SET timezone = 'Asia/Tokyo'");
  await link("one", "at timestamptz", "SELECT at FROM one");
  await rowsOf(reader, "SELECT * FROM one");
  expect(
    await rowsOf(source, "SELECT current_setting('datestyle') AS style, current_setting('timezone') AS zone"),
  ).toEqual([{ style: "SQL, DMY", zone: "Asia/Tokyo" }]);
  await source.exec("RESET ALL");
});

test("large and wide tables arrive as a whole", async () => {
  await source.exec(
    "CREATE TABLE many AS SELECT n AS id, repeat(md5(n::text), 4) AS words FROM generate_series(1, 200000) AS n",
  );
  await link("many", "id int, words text", "SELECT id, words FROM many");
  const sum = "SELECT count(*)::int AS rows, sum(hashtext(words))::text AS words FROM many";
  expect(await rowsOf(reader, sum)).toEqual(await rowsOf(source, sum));

  const names = Array.from({ length: 400 }, (_, index) => `c${String(index)}`);
  await source.exec(
    `CREATE TABLE wide AS SELECT ${names.map((name) => `repeat('${name}', 1000)::text AS ${name}`).join(", ")}`,
  );
  await link("wide", names.map((name) => `${name} text`).join(", "), "SELECT * FROM wide");
  const all = `SELECT md5(${names.join(" || ")}) AS all FROM wide`;
  expect(await rowsOf(reader, all)).toEqual(await rowsOf(source, all));
  await source.exec("DROP TABLE many, wide");
});

test("each query reads what is there now, also several times", async () => {
  await source.exec("CREATE TABLE live AS SELECT 1 AS id");
  await link("live", "id int", "SELECT id FROM live");
  expect(await rowsOf(reader, "SELECT id FROM live")).toEqual([{ id: 1 }]);
  await source.exec("INSERT INTO live VALUES (2)");
  expect(await rowsOf(reader, "SELECT count(*)::int AS pairs FROM live a CROSS JOIN live b")).toEqual([{ pairs: 4 }]);
  await source.exec("DELETE FROM live");
  expect(await rowsOf(reader, "SELECT id FROM live")).toEqual([]);
});

test("an error of the other database takes the place of the one about the file", async () => {
  await source.exec("CREATE TABLE gone AS SELECT 1 AS id");
  await link("gone", "id int", "SELECT id FROM gone");
  await source.exec("DROP TABLE gone");
  errors.length = 0;
  await expect(rowsOf(reader, "SELECT * FROM gone")).rejects.toMatchObject({ code: "58030" });
  expect(errors).toMatchObject([{ C: "42P01", M: 'relation "gone" does not exist' }]);
  // Neither of them is left in a broken transaction.
  expect(await rowsOf(reader, "SELECT 1 AS fine")).toEqual([{ fine: 1 }]);
  expect(await rowsOf(source, "SELECT 1 AS fine")).toEqual([{ fine: 1 }]);

  const query = new TextEncoder().encode("Q\0\0\0\0SELECT * FROM gone\0");
  new DataView(query.buffer).setUint32(1, query.length - 1);
  const received = reader.execProtocolRawSync(query);
  const before = new Uint8Array([7, 7, 7]); // The end of an earlier message.
  const explained = explain(join([before, received]), errors[0] ?? {});
  const text = new TextDecoder().decode(explained);
  expect(text).toContain('\0C42P01\0Mrelation "gone" does not exist\0Fconnection.c\0Rpgfdw_report_error\0\0Z');
  expect(text).not.toContain("COPY");
  expect(explained.subarray(0, 3)).toEqual(before);
  // The lengths fit: the columns, the error and ReadyForQuery.
  const kinds = [];
  for (let at = before.length; at < explained.length; at += 1 + new DataView(explained.buffer).getUint32(at + 1)) {
    kinds.push(String.fromCharCode(explained[at] ?? 0));
  }
  expect(kinds).toEqual(["T", "E", "Z"]);
  expect(explain(before, { M: "" })).toBe(before);
});

test("without the other database, reading says that it cannot be reached", async () => {
  mount(reader, "/other/none", undefined, "SELECT 1", (fields) => {
    errors.push(fields);
  });
  await reader.exec("CREATE FOREIGN TABLE nobody (id int) SERVER other OPTIONS (filename '/other/none')");
  errors.length = 0;
  await expect(rowsOf(reader, "SELECT * FROM nobody")).rejects.toMatchObject({ code: "58030" });
  expect(errors).toMatchObject([{ C: "08001" }]);
  const answer = new TextEncoder().encode("E\0\0\0\u0020SERROR\0VERROR\0C58030\0Mfile\0\0Z");
  expect(new TextDecoder().decode(explain(answer, errors[0] ?? {}))).toContain("\0Rconnect_pg_server\0");
});

test("the tables of the demo fit together", async () => {
  const [shop, tickets] = await Promise.all([PGlite.create({ extensions: { file_fdw } }), PGlite.create()]);
  await shop.exec(shopSql);
  for (const [path, query] of Object.entries(support.filesThere)) {
    mount(tickets, path, shop, query);
  }
  await tickets.exec(support.sql);
  for (const [path, query] of Object.entries(support.filesHere)) {
    mount(shop, path, tickets, query);
  }
  await shop.exec(`${support.combine}; ${support.analyze}`);

  const columns = (
    table: string,
  ) => `SELECT attname, atttypid::regtype::text AS type, col_description(attrelid, attnum) AS comment
    FROM pg_attribute WHERE attrelid = '${table}'::regclass AND attnum > 0 ORDER BY attnum`;
  expect(await rowsOf(shop, columns("support.tickets"))).toEqual(await rowsOf(tickets, columns("tickets")));
  const all = "SELECT to_json(t)::text AS ticket FROM TABLE t ORDER BY id";
  const received = await rowsOf(shop, all.replace("TABLE", "support.tickets"));
  expect(received).toEqual(await rowsOf(tickets, all.replace("TABLE", "tickets")));
  expect(received.length).toBeGreaterThan(500);
  // No ticket is from the future, about somebody else's order, or from before it.
  expect(
    await rowsOf(
      shop,
      `SELECT count(*)::int AS wrong FROM support.tickets LEFT JOIN orders ON orders.id = order_id
    WHERE opened_at > now() OR closed_at > now() OR closed_at < opened_at OR (closed_at IS NULL) <> (tickets.status = 'open')
      OR (order_id IS NULL) <> (topic = 'Question') OR orders.customer_id <> tickets.customer_id OR opened_at < ordered_at
      OR (rating IS NOT NULL AND closed_at IS NULL)`,
    ),
  ).toEqual([{ wrong: 0 }]);
  await Promise.all([shop.close(), tickets.close()]);
});
