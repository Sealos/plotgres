import { useMemo, useState } from "react";

import { Button, Dialog, ErrorBoundary } from "../ui";
import styles from "./CellDetail.module.css";
import { copyText } from "./clipboard";
import { formatJson } from "./formatJson";
import { displayText, type ResultSet, type Value } from "./resultSet";

interface CellDetailProps {
  result: ResultSet;
  row: number;
  column: number;
  onClose: () => void;
}

/** Shows one value in full. JSON is indented; the copy is the original. */
export function CellDetail({ result, row, column, onClose }: CellDetailProps) {
  const [copied, setCopied] = useState<"copied" | "failed">();
  const { name, type } = result.columns[column] ?? { name: "", type: "" };
  const value = result.value(row, column);
  const text = value === null ? "" : displayText(value, type);
  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={name === "" ? `Column ${String(column + 1)}` : name}
      actions={
        value === null ? undefined : (
          <>
            <span role="status" className={styles.outcome}>
              {copied === "copied" && "Copied"}
              {copied === "failed" && "The browser did not allow copying"}
            </span>
            <Button
              icon="copy"
              onClick={() => {
                copyText(text).then(
                  () => {
                    setCopied("copied");
                  },
                  () => {
                    setCopied("failed");
                  },
                );
              }}
            >
              Copy value
            </Button>
          </>
        )
      }
    >
      <ErrorBoundary title="This value cannot be shown">
        <CellValue row={row} value={value} type={type} />
      </ErrorBoundary>
    </Dialog>
  );
}

function CellValue({ row, value, type }: { row: number; value: Value; type: string }) {
  const isJson = type === "json" || type === "jsonb";
  const text = value === null ? "" : displayText(value, type);
  // Values can have megabytes, and this renders again while rows arrive.
  const { formatted, length } = useMemo(
    () => ({ formatted: (isJson ? formatJson(text) : undefined) ?? text, length: Array.from(text).length }),
    [isJson, text],
  );
  return (
    <>
      <p className={styles.facts}>
        Row {(row + 1).toLocaleString("en")}, <code>{type}</code>
        {value !== null && `, ${length.toLocaleString("en")} characters`}
      </p>
      {value === null ? (
        <p>
          This value is NULL: the database has no value here. That is different from an empty text.
        </p>
      ) : value === "" ? (
        <p>This is an empty text. It is a value with no characters, not NULL.</p>
      ) : (
        <pre className={styles.value} tabIndex={0} aria-label="Value">
          {formatted}
        </pre>
      )}
    </>
  );
}
