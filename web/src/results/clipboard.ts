import { displayText, isNumeric, isTemporal, type ResultSet } from "./resultSet";

/** A rectangle of cells. All bounds are included. */
export interface CellRange {
  top: number;
  bottom: number;
  left: number;
  right: number;
}

function quote(text: string): string {
  return /["\t\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
}

/** Types whose text PostgreSQL writes, so that it cannot be a formula. */
function hasFixedForm(type: string): boolean {
  return isNumeric(type) || isTemporal(type) || type === "money" || type === "interval";
}

/**
 * A spreadsheet runs text that starts with one of these characters as a formula,
 * which can send the sheet elsewhere. An apostrophe in front makes it plain text.
 * The server's CSV export follows the same rule.
 */
function neutralise(text: string): string {
  return /^[\t\r\n]*[=+\-@]/.test(text) ? `'${text}` : text;
}

/**
 * The cells as tab-separated values, which spreadsheets accept. A single cell is
 * copied as it is. NULL becomes an empty cell.
 */
export function rangeToText(result: ResultSet, range: CellRange): string {
  const text = (row: number, column: number) => {
    const value = result.value(row, column);
    return value === null ? "" : displayText(value, result.columns[column]?.type ?? "");
  };
  if (range.top === range.bottom && range.left === range.right) {
    return text(range.top, range.left);
  }
  const lines: string[] = [];
  for (let row = range.top; row <= range.bottom; row++) {
    const cells: string[] = [];
    for (let column = range.left; column <= range.right; column++) {
      const plain = text(row, column);
      cells.push(quote(hasFixedForm(result.columns[column]?.type ?? "") ? plain : neutralise(plain)));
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
