import { createFormat } from "../charts/format";
import { isReference } from "./resultSet";

const amounts = createFormat();
/** Four digits are often years, so they stay together. */
const amountsInColumns = createFormat({ fromFiveDigits: true });
const references = createFormat({ numbers: "plain" });

/**
 * How the numbers of a column are written: all of them alike, in the language of the browser. Those that
 * name something keep their digits together. What is copied is always PostgreSQL's text.
 */
export function numberWriter(column: string, inTable: boolean): (text: string) => string {
  if (isReference(column)) {
    return (text) => (/^\d+$/.test(text) ? text : references.number(text));
  }
  const format = inTable ? amountsInColumns : amounts;
  return (text) => format.number(text);
}
