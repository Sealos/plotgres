import type { Catalog, CatalogForeignKey, CatalogTable, TableKind } from "../sql/catalog";
import type { ParameterDeclaration } from "../sql/parameters";

interface TableOptions {
  kind?: TableKind;
  rows?: number;
  comment?: string;
  key?: string[];
  /** Column to "table.column", both in "public". */
  references?: Record<string, string>;
}

/** Columns as "name type", with "?" at the end if they can be null and a comment after "--". */
function table(name: string, columns: readonly string[], options: TableOptions = {}): CatalogTable {
  const { kind = "table", rows, comment, key, references = {} } = options;
  return {
    name,
    kind,
    ...(rows !== undefined && { estimated_rows: rows }),
    ...(comment !== undefined && { comment }),
    ...(key !== undefined && { primary_key: key }),
    columns: columns.map((text, index) => {
      const [definition = "", note] = text.split(" -- ");
      const [column = "", ...type] = definition.replace(/\?$/, "").split(" ");
      return {
        name: column.replaceAll("_/_", " "),
        position: index + 1,
        type: type.join(" "),
        type_oid: 0,
        ...(definition.endsWith("?") && { nullable: true }),
        ...(note !== undefined && { comment: note }),
      };
    }),
    foreign_keys: Object.entries(references).map(([column, target]): CatalogForeignKey => {
      const [to = "", toColumn = ""] = target.split(".");
      return {
        name: `${name}_${column}_fkey`,
        columns: [column],
        references: { schema: "public", table: to, columns: [toColumn] },
      };
    }),
  };
}

export const shopCatalog: Catalog = {
  loaded_at: "2026-01-31T12:00:00Z",
  schemas: [
    {
      name: "public",
      tables: [
        table(
          "customers",
          [
            "id bigint",
            "name text",
            "email text -- Lower case, unique",
            "country character(2)?",
            "created_at timestamp with time zone",
          ],
          {
            rows: 48_210,
            key: ["id"],
            comment: "People and companies that ordered at least once.",
          },
        ),
        table(
          "orders",
          [
            "id bigint",
            "customer_id bigint",
            "status text -- new, paid, shipped or returned",
            "total numeric(10,2)",
            "channel text?",
            "created_at timestamp with time zone",
            "Delivery_/_Note text?",
          ],
          {
            rows: 1_240_000,
            key: ["id"],
            references: { customer_id: "customers.id" },
            comment: "One row for each order, including those that were returned.",
          },
        ),
        table(
          "order_lines",
          ["order_id bigint", "line integer", "product_id bigint", "quantity integer", "price numeric(10,2)"],
          {
            rows: 3_900_000,
            key: ["order_id", "line"],
            references: { order_id: "orders.id", product_id: "products.id" },
          },
        ),
        table(
          "products",
          [
            "id bigint",
            "sku text",
            "name text",
            "category_id bigint?",
            "weight double precision?",
            "attributes jsonb?",
          ],
          {
            rows: 860,
            key: ["id"],
            references: { category_id: "categories.id" },
          },
        ),
        table("categories", ["id bigint", "name text", "parent_id bigint?"], {
          rows: 42,
          key: ["id"],
          references: { parent_id: "categories.id" },
        }),
        table("events", ["id bigint", "occurred_at timestamp with time zone", "kind text", "payload jsonb"], {
          kind: "partitioned_table",
          rows: 25_400_000,
        }),
        table("active_customers", ["id bigint", "name text", "last_order date?"], {
          kind: "view",
          comment: "Customers with an order in the last 90 days.",
        }),
        table("daily_revenue", ["day date", "channel text?", "orders bigint", "revenue numeric"], {
          kind: "materialized_view",
          rows: 4100,
        }),
      ],
    },
    {
      name: "Warehouse",
      tables: [
        table("bins", ["code text", "product_id bigint?", "quantity integer"], { rows: 1900, key: ["code"] }),
        table("moves", ["id bigint", "from_bin text?", "to_bin text?", "moved_at timestamp with time zone"]),
      ],
    },
    { name: "archive", tables: [] },
  ],
};

export function largeCatalog(): Catalog {
  return {
    loaded_at: "2026-01-31T12:00:00Z",
    truncated: true,
    schemas: [
      {
        name: "public",
        tables: Array.from({ length: 1000 }, (_, index) =>
          table(
            `measurements_${String(index).padStart(4, "0")}`,
            Array.from({ length: 20 }, (__, column) => `value_${String(column)} double precision?`),
            { rows: index * 977 },
          ),
        ),
      },
    ],
  };
}

export const orderSql = `-- Orders and revenue for each day and channel
with recent as (
  select o.id, o.channel, o.total, o.created_at
  from orders o
  join customers c on c.id = o.customer_id
  where o.created_at >= {{since}}
    and o.status <> 'returned'
    and ({{country}}::text is null or c.country = {{country}})
)
select
  date_trunc('day', created_at)::date as day,
  count(*) filter (where channel = 'online') as "Online",
  count(*) filter (where channel = 'store') as "In store",
  count(*) filter (where channel = 'partner') as "Partners"
from recent
where total > {{minimum}}
group by 1
order by 1;`;

export const orderParameters: readonly ParameterDeclaration[] = [
  { name: "since", label: "Ordered since", type: "date", defaultValue: "2026-01-01", required: true },
  { name: "country", label: "Country", type: "text", defaultValue: null, required: false },
  { name: "minimum", label: "Minimum total", type: "number", defaultValue: "0", required: false },
];

const scan = {
  "Node Type": "Seq Scan",
  "Parallel Aware": true,
  "Relation Name": "orders",
  Schema: "public",
  Alias: "o",
  "Startup Cost": 0,
  "Total Cost": 28_411.5,
  "Plan Rows": 1240,
  Filter: "((created_at >= '2026-01-01'::date) AND (status <> 'returned'::text))",
};
const customers = {
  "Node Type": "Seq Scan",
  "Relation Name": "customers",
  Schema: "public",
  Alias: "c",
  "Startup Cost": 0,
  "Total Cost": 892.1,
  "Plan Rows": 48_210,
};
const hash = { "Node Type": "Hash", "Startup Cost": 892.1, "Total Cost": 892.1, "Plan Rows": 48_210 };
const join = {
  "Node Type": "Hash Join",
  "Join Type": "Inner",
  "Startup Cost": 1494.7,
  "Total Cost": 29_951.2,
  "Plan Rows": 1240,
  "Hash Cond": "(o.customer_id = c.id)",
};
const gather = {
  "Node Type": "Gather",
  "Startup Cost": 2494.7,
  "Total Cost": 31_249,
  "Plan Rows": 2976,
  "Workers Planned": 2,
};
const sort = {
  "Node Type": "Sort",
  "Startup Cost": 31_420,
  "Total Cost": 31_427.5,
  "Plan Rows": 2976,
  "Sort Key": ["((date_trunc('day'::text, o.created_at))::date)"],
};
const group = {
  "Node Type": "Aggregate",
  Strategy: "Sorted",
  "Startup Cost": 31_420,
  "Total Cost": 31_502.2,
  "Plan Rows": 200,
  "Group Key": ["((date_trunc('day'::text, o.created_at))::date)"],
};
const ran = (rows: number, time: number, loops = 1) => ({
  "Actual Rows": rows,
  "Actual Total Time": time,
  "Actual Loops": loops,
});

export const estimatedPlan = [
  {
    Plan: {
      ...group,
      Plans: [
        { ...sort, Plans: [{ ...gather, Plans: [{ ...join, Plans: [scan, { ...hash, Plans: [customers] }] }] }] },
      ],
    },
  },
];

export const measuredPlan = [
  {
    Plan: {
      ...group,
      ...ran(180, 402.8),
      Plans: [
        {
          ...sort,
          ...ran(161_200, 371.2),
          "Sort Space Type": "Disk",
          "Sort Space Used": 7120,
          Plans: [
            {
              ...gather,
              ...ran(161_200, 248.4),
              "Workers Launched": 2,
              Plans: [
                {
                  ...join,
                  ...ran(53_733, 231.9, 3),
                  Plans: [
                    { ...scan, ...ran(53_733, 182.4, 3), "Rows Removed by Filter": 359_600 },
                    { ...hash, ...ran(48_210, 24.1, 3), Plans: [{ ...customers, ...ran(48_210, 9.7, 3) }] },
                  ],
                },
              ],
            },
          ],
        },
      ],
    },
    "Planning Time": 0.84,
    "Execution Time": 405.3,
  },
];
