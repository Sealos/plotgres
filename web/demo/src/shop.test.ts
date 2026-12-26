import { PGlite } from "@electric-sql/pglite";
import { afterAll, beforeAll, expect, test } from "vitest";

import shop from "./shop.sql?raw";

let database: PGlite;
beforeAll(async () => { database = await PGlite.create(); }, 60_000);
afterAll(() => database.close());

/** How much more each country bought in the last month than in the one before, the largest first. */
async function growth(now: string, zone: string) {
  await database.exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public; DROP ROLE IF EXISTS plotgres_reader; SET timezone = '${zone}'`);
  const moment = `timestamptz '${now}'`;
  const month = `date_trunc('month', ${moment}::timestamptz)`;
  await database.exec(`SELECT set_config('shop.last_month', (${month} - interval '1 month')::text, false)`);
  await database.exec(shop.replaceAll("now()", moment));
  await database.exec(`SET timezone = '${zone}'`); // The shop leaves the one of the server.
  const { rows } = await database.query<{ country: string; change: number }>(`
    SELECT country, (coalesce(sum(total) FILTER (WHERE ordered_at >= ${month} - interval '1 month'), 0)
      - coalesce(sum(total) FILTER (WHERE ordered_at < ${month} - interval '1 month'), 0))::float AS change
    FROM orders JOIN customers ON customers.id = customer_id
    WHERE status <> 'cancelled' AND ordered_at >= ${month} - interval '2 months' AND ordered_at < ${month}
    GROUP BY country ORDER BY change DESC`);
  return rows;
}

// The first dashboard says so. December and January are the hardest, because everything else changes too.
test.each([
  ["2026-12-26 15:00+00", "UTC"], ["2027-01-01 00:30+00", "UTC"], ["2027-01-31 23:59+00", "UTC"], ["2027-02-10 09:00+00", "UTC"],
  ["2027-03-15 12:00+00", "UTC"], ["2027-07-01 06:00+00", "UTC"], ["2027-08-20 18:00+00", "UTC"], ["2027-09-30 12:00+00", "UTC"],
  // Where the month is another one than in UTC.
  ["2027-02-01 03:00+00", "America/New_York"], ["2027-04-30 20:00+00", "Asia/Tokyo"],
])("Italy grew the most last month, seen at %s in %s", async (now, zone) => {
  const [first, second] = await growth(now, zone);
  expect(first?.country).toBe("Italy");
  expect(first?.change).toBeGreaterThan(Math.abs(second?.change ?? 0));
}, 60_000);
