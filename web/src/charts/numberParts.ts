import { browserLanguage } from "./format";

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Where a written number may go on in another line: after a separator of thousands, and before the decimals. Elsewhere, its first line would read as another number. */
export function numberParts(text: string, language = browserLanguage()): readonly string[] {
  const separators = new Intl.NumberFormat(language, { useGrouping: "always" }).formatToParts(12345.6);
  const [group = ",", decimal = "."] = ["group", "decimal"].map((type) => separators.find((part) => part.type === type)?.value);
  return text.split(new RegExp(`(?<=\\d${escaped(group)})(?=\\d{3})|(?<=\\d)(?=${escaped(decimal)}\\d)`));
}
