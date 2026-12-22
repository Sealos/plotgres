import { formatDialect, postgresql } from "sql-formatter";

import { parameterPattern } from "./parameterGrammar";

/** The part that needs the library. Import format.ts instead, which loads it on first use. */
export function formatWithLibrary(sql: string): string {
  return formatDialect(sql, {
    dialect: postgresql,
    paramTypes: { custom: [{ regex: parameterPattern }] },
    keywordCase: "preserve",
    tabWidth: 2,
    expressionWidth: 60,
  });
}
