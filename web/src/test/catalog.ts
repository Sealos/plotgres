import type { Catalog, CatalogTable } from "../sql/catalog";

const table = (
  name: string,
  columns: Record<string, string>,
  more: Partial<Omit<CatalogTable, "name" | "columns">> = {},
): CatalogTable => ({
  name,
  kind: "table",
  columns: Object.entries(columns).map(([column, type], index) => ({
    name: column,
    position: index + 1,
    type,
    type_oid: 25,
  })),
  ...more,
});

/** A small schema with foreign keys, a name that needs quotes and a second schema. */
export const shop: Catalog = {
  loaded_at: "2026-01-31T12:00:00Z",
  schemas: [
    {
      name: "public",
      tables: [
        table(
          "customers",
          { id: "bigint", name: "text", country: "text" },
          { primary_key: ["id"], estimated_rows: 1200 },
        ),
        table(
          "orders",
          { id: "bigint", customer_id: "bigint", total: "numeric", "Order Date": "date" },
          {
            primary_key: ["id"],
            comment: "One row for each order",
            foreign_keys: [
              {
                name: "orders_customer",
                columns: ["customer_id"],
                references: { schema: "public", table: "customers", columns: ["id"] },
              },
            ],
          },
        ),
        table(
          "order_lines",
          { order_id: "bigint", line: "integer", product_id: "bigint", quantity: "integer" },
          {
            primary_key: ["order_id", "line"],
            foreign_keys: [
              {
                name: "lines_order",
                columns: ["order_id"],
                references: { schema: "public", table: "orders", columns: ["id"] },
              },
            ],
          },
        ),
        table("daily_orders", { day: "date", orders: "bigint" }, { kind: "materialized_view" }),
      ],
    },
    {
      name: "Stock",
      tables: [
        table("bins", { warehouse: "text", bin: "text" }),
        table(
          "moves",
          { id: "bigint", warehouse: "text", bin: "text" },
          {
            foreign_keys: [
              {
                name: "moves_bin",
                columns: ["warehouse", "bin"],
                references: { schema: "Stock", table: "bins", columns: ["warehouse", "bin"] },
              },
            ],
          },
        ),
      ],
    },
  ],
};

/** The same shop, in which a check lists the values of `customers.country`. */
export const shopWithValues: Catalog = {
  ...shop,
  types: { "25": { category: "text" } },
  schemas: shop.schemas.map((schema) => ({
    ...schema,
    tables: schema.tables.map((each) => ({
      ...each,
      columns: each.columns.map((column) =>
        column.name === "country" ? { ...column, allowed: ["ch", "de", "it's"] } : column,
      ),
    })),
  })),
};

/** As large as the biggest schema that has to stay fast. */
export function hugeCatalog(tables = 1000, columns = 20): Catalog {
  return {
    loaded_at: "2026-01-31T12:00:00Z",
    schemas: [
      {
        name: "public",
        tables: Array.from({ length: tables }, (_, index) =>
          table(
            `table_${String(index)}`,
            Object.fromEntries(Array.from({ length: columns }, (__, column) => [`column_${String(column)}`, "text"])),
          ),
        ),
      },
    ],
  };
}
