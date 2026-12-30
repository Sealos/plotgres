import { PGlite } from "@electric-sql/pglite";
import { afterAll, beforeAll, expect, test } from "vitest";

import { shopFor } from "./shop";

let database: PGlite;
beforeAll(async () => {
  database = await PGlite.create();
}, 60_000);
afterAll(() => database.close());

/** Makes the shop as somebody gets it at this moment. */
async function open(now: string, zone: string, browserZone = zone) {
  await database.exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public; DROP ROLE IF EXISTS plotgres_reader`);
  await database.exec(shopFor(browserZone).replaceAll("now()", `timestamptz '${now}'`));
  await database.exec(`SET timezone = '${zone}'`); // As the connection, and not as the shop leaves it.
}

/** How much more each country bought in the last month than in the one before, the largest first. */
async function growth(now: string, zone: string, browserZone = zone) {
  await open(now, zone, browserZone);
  const month = `date_trunc('month', timestamptz '${now}')`;
  const { rows } = await database.query<{ country: string; change: number }>(`
    SELECT country, (coalesce(sum(total) FILTER (WHERE ordered_at >= ${month} - interval '1 month'), 0)
      - coalesce(sum(total) FILTER (WHERE ordered_at < ${month} - interval '1 month'), 0))::float AS change
    FROM orders JOIN customers ON customers.id = customer_id
    WHERE status <> 'cancelled' AND ordered_at >= ${month} - interval '2 months' AND ordered_at < ${month}
    GROUP BY country ORDER BY change DESC`);
  return rows;
}

/** It is the first in the list of "What changed?", so nobody lost more either. */
function expectItaly(rows: { country: string; change: number }[]) {
  const others = rows.filter(({ country }) => country !== "Italy").map(({ change }) => Math.abs(change));
  expect(others).toHaveLength(5);
  expect(rows.find(({ country }) => country === "Italy")?.change).toBeGreaterThan(Math.max(...others));
}

// The first dashboard says so. December and January are the hardest, because everything else changes too.
test.each([
  ["2026-12-26 15:00+00", "UTC"],
  ["2027-01-01 00:30+00", "UTC"],
  ["2027-01-31 23:59+00", "UTC"],
  ["2027-02-10 09:00+00", "UTC"],
  ["2027-03-15 12:00+00", "UTC"],
  ["2027-07-01 06:00+00", "UTC"],
  ["2027-08-20 18:00+00", "UTC"],
  ["2027-09-30 12:00+00", "UTC"],
  // Where the month is another one than in UTC.
  ["2027-02-01 03:00+00", "America/New_York"],
  ["2027-04-30 20:00+00", "Asia/Tokyo"],
])(
  "Italy grew the most last month, seen at %s in %s",
  async (now, zone) => {
    expectItaly(await growth(now, zone));
  },
  60_000,
);

test("a time zone that PostgreSQL does not know is UTC for the shop as for the connection", async () => {
  expectItaly(await growth("2027-02-01 03:00+00", "UTC", "Mars/Olympus' Mons"));
}, 60_000);

// The examples of charts ask for full days and full months, which begin at another time than in UTC.
test.each([
  ["2027-04-30 20:00+00", "Asia/Tokyo", "2027-04-01", "2027-05-01"],
  ["2027-02-01 03:00+00", "America/New_York", "2026-12-01", "2027-01-31"],
])(
  "targets and visits have the days of the connection, seen at %s in %s",
  async (now, zone, lastTarget, today) => {
    await open(now, zone);
    const {
      rows: [last],
    } = await database.query(
      `SELECT (SELECT max(month)::text FROM targets) AS target, (SELECT max(day)::text FROM web_visits) AS day`,
    );
    expect(last).toEqual({ target: lastTarget, day: today });
    const { rows: different } = await database.query(`
    SELECT day, payments, orders FROM (SELECT day, sum(payments) AS payments FROM web_visits GROUP BY day) AS paid
    FULL JOIN (SELECT ordered_at::date AS day, count(*) AS orders FROM orders WHERE channel = 'Web shop' GROUP BY 1) AS ordered USING (day)
    WHERE day >= (SELECT min(day) FROM web_visits) AND payments IS DISTINCT FROM orders`);
    expect(different).toEqual([]);
  },
  60_000,
);
