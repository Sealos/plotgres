import { displayText, isNumeric, isTemporal, type ResultSet } from "./resultSet";

/** A rectangle of cells. All bounds are included. */
export interface CellRange {
  top: number;
  bottom: number;
  left: number;
  right: number;
}

const quote = (text: string) => `"${text.replaceAll('"', '""')}"`;

/** Types whose text PostgreSQL writes, so that it cannot be a formula. */
function hasFixedForm(type: string): boolean {
  return isNumeric(type) || isTemporal(type) || type === "money" || type === "interval";
}

/**
 * A spreadsheet runs text that starts with one of these characters as a formula,
 * which can send the sheet elsewhere. An apostrophe in front makes it plain text.
 * A signed number is no formula. A CSV export of the server must follow the same rule.
 */
function neutralise(text: string): string {
  const isNumber = /^[+-](\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(text);
  return !isNumber && /^[\t\r\n]*[=+\-@]/.test(text) ? `'${text}` : text;
}

/**
 * The cells as tab-separated values, which spreadsheets accept. A single cell is
 * copied as it is, unless it would spread over several cells. NULL becomes an empty cell.
 */
export function rangeToText(result: ResultSet, range: CellRange): string {
  const text = (row: number, column: number) => {
    const value = result.value(row, column);
    return value === null ? "" : displayText(value, result.columns[column]?.type ?? "");
  };
  if (range.top === range.bottom && range.left === range.right) {
    const single = text(range.top, range.left);
    return /[\t\r\n]/.test(single) ? quote(single) : single;
  }
  const lines: string[] = [];
  for (let row = range.top; row <= range.bottom; row++) {
    const cells: string[] = [];
    for (let column = range.left; column <= range.right; column++) {
      const plain = text(row, column);
      const safe = hasFixedForm(result.columns[column]?.type ?? "") ? plain : neutralise(plain);
      cells.push(/["\t\r\n]/.test(safe) ? quote(safe) : safe);
    }
    lines.push(cells.join("\t"));
  }
  return lines.join("\n");
}

/** Rejects if the browser refuses. */
export async function copyText(text: string): Promise<void> {
  // The type hides that browsers offer it only over HTTPS and on localhost, while
  // Plotgres may run over plain HTTP in a private network.
  const clipboard = navigator.clipboard as Clipboard | undefined;
  if (clipboard !== undefined) {
    await clipboard.writeText(text);
    return;
  }
  let copied = false as boolean;
  const onCopy = (event: ClipboardEvent) => {
    event.preventDefault();
    event.stopImmediatePropagation();
    event.clipboardData?.setData("text/plain", text);
    copied = true;
  };
  document.addEventListener("copy", onCopy, { capture: true });
  try {
    // Deprecated, but the only way without a secure context.
    // eslint-disable-next-line @typescript-eslint/no-deprecated
    document.execCommand("copy");
  } finally {
    document.removeEventListener("copy", onCopy, { capture: true });
  }
  if (!copied) {
    throw new Error("The browser refused to copy.");
  }
}
