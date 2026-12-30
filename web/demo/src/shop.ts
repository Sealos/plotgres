import sql from "./shop.sql?raw";

/** Makes the shop, whose months are those of a time zone. If PostgreSQL does not know it, they are those of UTC, as in example.ts. */
export const shopFor = (timeZone: string) =>
  `SELECT set_config('shop.time_zone', '${timeZone.replaceAll("'", "''")}', false);\n${sql}`;
