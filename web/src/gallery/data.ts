import { ResultBuilder, type ResultColumn, resultFromColumns, type ResultSet, type Value } from "../results/resultSet";

/** Repeatable, so that screenshots can be compared. */
function randomNumbers(seed: number) {
  let state = seed;
  return () => {
    state = (state * 1_103_515_245 + 12_345) % 2_147_483_648;
    return state / 2_147_483_648;
  };
}

const day = 86_400_000;
const isoDate = (time: number) => new Date(time).toISOString().slice(0, 10);
const start = Date.UTC(2026, 0, 1);

const orderColumns: ResultColumn[] = [
  { name: "order_id", type: "bigint" },
  { name: "customer", type: "text" },
  { name: "status", type: "text" },
  { name: "total", type: "numeric" },
  { name: "paid", type: "boolean" },
  { name: "created_at", type: "timestamp with time zone" },
  { name: "note", type: "text" },
  { name: "details", type: "jsonb" },
];

export function orders(rowCount: number): ResultSet {
  const random = randomNumbers(7);
  const pick = (values: readonly string[]) => values[Math.floor(random() * values.length)] ?? "";
  const notes: readonly Value[] = [
    null,
    "",
    "Leave at the door",
    '<img src=x onerror="alert(1)">',
    "First line\nSecond line, which makes this a longer note about how the parcel should be delivered on a working day.",
  ];
  const builder = new ResultBuilder(orderColumns);
  const rows = Array.from({ length: rowCount }, (_, row): Value[] => [
    // Beyond the integers that a JavaScript number can hold.
    String(9_007_199_254_740_993n + BigInt(row)),
    pick(["Ada Rossi", "Björk Jónsdóttir", "Chen Wei", "Dmitri Orlov", "Efua Mensah"]),
    pick(["shipped", "pending", "returned", "delivered"]),
    row % 9 === 4 ? null : `${String(Math.floor(random() * 4000))}.${String(Math.floor(random() * 90) + 10)}`,
    random() > 0.3 ? "t" : "f",
    `${isoDate(start + row * 3_600_000)} ${String(row % 24).padStart(2, "0")}:15:00+00`,
    notes[row % notes.length] ?? null,
    `{"items": [{"sku": "A-${String(row)}", "weight": 1.50}, {"sku": "B-7", "weight": 12345678901234567890}], "gift": ${String(row % 2 === 0)}}`,
  ]);
  builder.append(rows);
  return builder.snapshot(rowCount >= 50_000);
}

export function wide(rowCount: number, columnCount: number): ResultSet {
  const random = randomNumbers(3);
  const columns = Array.from({ length: columnCount }, (_, column) => ({
    name: `measure_${String(column + 1)}`,
    type: column % 3 === 0 ? "text" : "double precision",
  }));
  return resultFromColumns(
    columns,
    columns.map(({ type }) =>
      Array.from({ length: rowCount }, () =>
        type === "text" ? `value ${String(Math.floor(random() * 1000))}` : String(random() * 1000),
      ),
    ),
  );
}

/** Orders per month, channel and region, as GROUP BY makes them: without a row where there were none. */
export function monthlyOrders(channelCount: number, truncated = false): ResultSet {
  const random = randomNumbers(5);
  const names = ["Online", "In store", "Partners", "Phone", "Market", "Catalogue", "Reseller", "Trade fair"];
  const channels = Array.from({ length: channelCount }, (_, index) => names[index] ?? `Partner ${String(index + 1)}`);
  const rows = Array.from({ length: 12 }, (_, month) => month).flatMap((month) =>
    channels.flatMap((channel, index) =>
      ["North", "South"].flatMap((region): Value[][] =>
        random() < 0.06
          ? []
          : [
              [
                `2026-${String(month + 1).padStart(2, "0")}-01`,
                channel,
                region,
                ((random() * 9000) / (index + 1) + 400).toFixed(2),
              ],
            ],
      ),
    ),
  );
  return resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "channel", type: "text" },
      { name: "region", type: "text" },
      { name: "revenue", type: "numeric" },
    ],
    [0, 1, 2, 3].map((column) => rows.map((row) => row[column] ?? null)),
    truncated,
  );
}

/** Daily numbers with a few gaps. */
export function daily(days: number, truncated = false): ResultSet {
  const random = randomNumbers(11);
  const levels = [420, 310, 180];
  return resultFromColumns(
    [
      { name: "day", type: "date" },
      { name: "Online", type: "bigint" },
      { name: "In store", type: "bigint" },
      { name: "Partners", type: "bigint" },
    ],
    [
      Array.from({ length: days }, (_, index) => isoDate(start + index * day)),
      ...levels.map((level, series) => {
        let value = level;
        return Array.from({ length: days }, (_, index) => {
          value = Math.max(20, value + (random() - 0.48) * 40);
          return series === 1 && index % 40 > 34 ? null : String(Math.round(value));
        });
      }),
    ],
    truncated,
  );
}

export const regions: ResultSet = resultFromColumns(
  [
    { name: "region", type: "text" },
    { name: "revenue", type: "numeric" },
    { name: "costs", type: "numeric" },
    { name: "profit", type: "numeric" },
  ],
  [
    ["North", "South", "<b>East</b>", "West", null, "Islands"],
    ["48210.55", "39120.00", "27880.10", "22005.75", "6120.40", "3100.00"],
    ["31000.00", "30250.80", "29100.00", "15400.25", "5000.00", "2900.10"],
    ["17210.55", "8869.20", "-1219.90", "6605.50", "1120.40", "199.90"],
  ],
);

export const products: ResultSet = resultFromColumns(
  [
    { name: "product", type: "text" },
    { name: "orders", type: "bigint" },
  ],
  [
    ["Lamp", "Chair", "Desk", "Shelf", "Rug", "Mirror", "Clock", "Vase", "Hook", "Tray", "Frame"],
    ["412", "355", "290", "214", "160", "121", "84", "60", "31", "22", "9"],
  ],
);

export const eightSeries: ResultSet = resultFromColumns(
  [
    { name: "month", type: "integer" },
    ...Array.from({ length: 8 }, (_, i) => ({ name: `Team ${String(i + 1)}`, type: "integer" })),
  ],
  [
    Array.from({ length: 12 }, (_, i) => String(i + 1)),
    ...Array.from({ length: 8 }, (_, series) =>
      Array.from({ length: 12 }, (_, i) => String(Math.round(20 + series * 11 + 7 * Math.sin(i / 2 + series)))),
    ),
  ],
);

export function points(count: number): ResultSet {
  const random = randomNumbers(5);
  const x = Array.from({ length: count }, () => random() * 100);
  return resultFromColumns(
    [
      { name: "weight", type: "double precision" },
      { name: "price", type: "double precision" },
      { name: "cost", type: "double precision" },
    ],
    [
      x.map(String),
      x.map((value) => String(value * 2 + random() * 60)),
      x.map((value) => String(value + random() * 40)),
    ],
  );
}
