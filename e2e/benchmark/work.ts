import { setTimeout } from "node:timers/promises";

import type { Person, Product } from "./stack.ts";

/** The dashboard: eight questions about the last weeks of the data, each quick for PostgreSQL. */
const since = (days: number) => `o.created_at >= timestamp '2025-12-30' - interval '${String(days)} days'`;
export const cards = [
  { name: "Revenue of 30 days", sql: `SELECT sum(total) AS revenue FROM orders o WHERE ${since(30)}` },
  { name: "Orders of 30 days", sql: `SELECT count(*) AS orders FROM orders o WHERE ${since(30)}` },
  {
    name: "Revenue by day",
    sql: `SELECT date_trunc('day', created_at) AS day, sum(total) AS revenue FROM orders o WHERE ${since(90)} GROUP BY 1 ORDER BY 1`,
  },
  {
    name: "Orders by status",
    sql: `SELECT status, count(*) AS orders FROM orders o WHERE ${since(90)} GROUP BY 1 ORDER BY 1`,
  },
  {
    name: "Revenue by country",
    sql: `SELECT c.country, sum(o.total) AS revenue FROM orders o JOIN customers c ON c.id = o.customer_id WHERE ${since(30)} GROUP BY 1 ORDER BY 2 DESC`,
  },
  {
    name: "Best products",
    sql: `SELECT p.name, sum(o.quantity) AS pieces FROM orders o JOIN products p ON p.id = o.product_id WHERE ${since(30)} GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 10`,
  },
  {
    name: "Categories by week",
    sql: `SELECT date_trunc('week', o.created_at) AS week, p.category, sum(o.total) AS revenue FROM orders o JOIN products p ON p.id = o.product_id WHERE ${since(60)} GROUP BY 1, 2 ORDER BY 1, 2`,
  },
  {
    name: "Newest orders",
    sql: "SELECT o.id, c.name, o.status, o.total, o.created_at FROM orders o JOIN customers c ON c.id = o.customer_id ORDER BY o.created_at DESC LIMIT 200",
  },
];

/** Metabase shows at most 2,000 rows of SQL, so nothing here has more. */
const question = (customer: number) =>
  `SELECT o.*, c.name, c.country FROM orders o JOIN customers c ON c.id = o.customer_id WHERE o.customer_id BETWEEN ${String(customer)} AND ${String(customer + 9)} ORDER BY o.id LIMIT 2000`;

/** Half of all orders. */
export const large = (rows: number) => `SELECT * FROM orders ORDER BY id LIMIT ${String(rows)}`;

/** Always the same numbers between 0 and 1 for a seed (mulberry32). */
function numbers(seed: number) {
  let state = seed;
  return () => {
    state = (state + 0x6d2b79f5) | 0;
    let mixed = Math.imul(state ^ (state >>> 15), 1 | state);
    mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
    return ((mixed ^ (mixed >>> 14)) >>> 0) / 2 ** 32;
  };
}

export interface Work {
  /** Milliseconds. */
  cards: number[];
  dashboards: number[];
  questions: number[];
  failures: number;
  firstFailure?: string;
  /** Seconds until the last one had the last answer. */
  seconds: number;
}

/** Everybody opens the dashboard and asks a question, again and again. With pauses, that is a small team. Without, it is as much as the product can do. */
export async function work(product: Product, seconds: number, pauses: boolean, seed: number): Promise<Work> {
  const done: Work = { cards: [], dashboards: [], questions: [], failures: 0, seconds: 0 };
  const started = performance.now();
  const isOver = () => performance.now() - started > seconds * 1000;
  const timed = async (times: number[], act: () => Promise<unknown>) => {
    const begun = performance.now();
    try {
      await act();
      times.push(performance.now() - begun);
    } catch (error) {
      done.failures++;
      done.firstFailure ??= String(error);
      await setTimeout(100); // Whoever is refused at once must not ask thousands of times.
    }
  };
  await Promise.all(
    product.people.map(async (person, index) => {
      const random = numbers(seed * 1000 + index);
      const pause = async (least: number, most: number) => {
        if (pauses) {
          await setTimeout((least + (most - least) * random()) * 1000);
        }
      };
      await pause(0, 3);
      while (!isOver()) {
        await timed(done.dashboards, () => openDashboard(product, person, done, timed));
        await pause(1, 4);
        if (!isOver()) {
          await timed(done.questions, () => product.ask(person, question(1 + Math.floor(random() * 9990))));
          await pause(1, 3);
        }
      }
    }),
  );
  done.seconds = (performance.now() - started) / 1000;
  return done;
}

async function openDashboard(
  product: Product,
  person: Person,
  done: Work,
  timed: (times: number[], act: () => Promise<unknown>) => Promise<void>,
) {
  const left = await product.openDashboard(person);
  if (left.length !== cards.length) {
    throw new Error(`The dashboard has ${String(left.length)} cards`);
  }
  const before = done.failures;
  await Promise.all(
    Array.from({ length: product.cardsAtOnce }, async () => {
      for (let next = left.shift(); next !== undefined; next = left.shift()) {
        await timed(done.cards, next);
      }
    }),
  );
  // The failures of others count here too. Then the time is not used, which harms nothing.
  if (done.failures > before) {
    done.failures--;
    throw new Error(done.firstFailure ?? "A card failed");
  }
}
