import { expect, it } from "vitest";

import { adviceFor } from "./advice";

it.each([
  [
    "SELECT * from orders where [[ status == {{state}} ]]",
    "SELECT * from orders where true [[ AND status = {{state}} ]]",
  ],
  [
    "select 1 from a where [[ b = {{b}} ]] [[ and c = {{c}} ]] order by 1",
    "select 1 from a where true [[ AND b = {{b}} ]] [[ and c = {{c}} ]] order by 1",
  ],
  [
    "select (select 1 from a where [[ b = {{b}} or c = 1 ]])",
    "select (select 1 from a where true [[ AND (b = {{b}} or c = 1) ]])",
  ],
  ["select 1 from a where [[ b = {{b}} ]] and c = 1", "select 1 from a where true [[ AND b = {{b}} ]] and c = 1"],
  [
    "select 1 from a where [[ b = {{b}} ]] [[ order by {{c}} ]]",
    "select 1 from a where true [[ AND b = {{b}} ]] [[ order by {{c}} ]]",
  ],
  ["select 1 from a where b == 1", "select 1 from a where b = 1"],
])("corrects %s", (sql, corrected) => {
  expect(adviceFor(sql)?.sql).toBe(corrected);
  expect(adviceFor(corrected)).toBeUndefined();
});

it.each([
  "select 1 from a where true [[ and b = {{b}} ]]",
  "select 1 from a where [[ b = {{b}} and ]] c = 1",
  "select 1 from a where [[ b = {{b}} ]] or c = 1",
  "select 1 from a where [[ b = {{b}} or c = 1 ]] and d = 1",
  "select 1 from a where [[ b = {{b}} or c = 1 ]] [[ and d = {{d}} ]]",
  "select 1 from a where [[ order by {{b}} ]]",
  "select 1 from a where [[ b = {{b}} -- or not\n ]]",
  "select 1 from a where [[ b = {{b}}",
  "select '==', \"==\" from a -- ==",
  "select ARRAY[[1, 2]] where a[b[1]] = 1",
])("has nothing to say about %s", (sql) => {
  expect(adviceFor(sql)).toBeUndefined();
});
