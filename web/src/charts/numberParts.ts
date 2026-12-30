import { browserLanguage } from "./format";

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Where a written number may go on in another line: after a separator of thousands, and before the decimals. Elsewhere, its first line would read as another number. */
export function numberParts(text: string, language = browserLanguage()): readonly string[] {
  const separators = new Intl.NumberFormat(language, { useGrouping: "always" }).formatToParts(12345.6);
  const [group = ",", decimal = "."] = ["group", "decimal"].map(
    (type) => separators.find((part) => part.type === type)?.value,
  );
  // Digits of any script, in groups of three or, as in India, also of two.
  return text.split(
    new RegExp(
      `(?<=\\p{Nd}${escaped(group)})(?=\\p{Nd}{2,3}(?!\\p{Nd}))|(?<=\\p{Nd})(?=${escaped(decimal)}\\p{Nd})`,
      "u",
    ),
  );
}
