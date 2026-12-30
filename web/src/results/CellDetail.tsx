import { useMemo, useState } from "react";

import { Button, Dialog, ErrorBoundary } from "../ui";
import styles from "./CellDetail.module.css";
import { copyText } from "./clipboard";
import { formatJson } from "./formatJson";
import { CellLink } from "./links";
import { dateWriter } from "./readable";
import { displayText, type ResultSet, type Value } from "./resultSet";

interface CellDetailProps {
  result: ResultSet;
  row: number;
  column: number;
  /** Where the cell leads. */
  address?: string | undefined;
  /** What else can be done with it, if there is something. */
  action?: string | undefined;
  onAction?: () => void;
  onClose: () => void;
}

/** Shows one value in full. JSON is indented; the copy is the original. */
export function CellDetail({ result, row, column, address, action, onAction, onClose }: CellDetailProps) {
  const [copied, setCopied] = useState<"copied" | "failed">();
  const { name, type, title, period } = result.columns[column] ?? { name: "", type: "" };
  const heading = title ?? name;
  const value = result.value(row, column);
  const text = value === null ? "" : displayText(value, type);
  return (
    <Dialog
      open
      wide
      onClose={onClose}
      title={heading === "" ? `Column ${String(column + 1)}` : heading}
      actions={
        <>
          {action !== undefined && <Button onClick={onAction}>{action}</Button>}
          {value !== null && (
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
          )}
        </>
      }
    >
      <ErrorBoundary title="This value cannot be shown">
        <CellValue
          row={row}
          value={value}
          type={type}
          name={title === undefined ? undefined : name}
          written={value === null ? undefined : dateWriter(period)?.(value)}
        />
        {address !== undefined && (
          <p className={styles.address}>
            Leads to <CellLink address={address}>{address}</CellLink>
          </p>
        )}
      </ErrorBoundary>
    </Dialog>
  );
}

interface CellValueProps {
  row: number;
  value: Value;
  type: string;
  /** What SQL and files call the column, if its heading is another one. */
  name: string | undefined;
  /** How the table writes it, if that is not the value itself. */
  written: string | undefined;
}

function CellValue({ row, value, type, name, written }: CellValueProps) {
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
        Row {(row + 1).toLocaleString("en")},{" "}
        {name !== undefined && (
          <>
            <code>{name}</code>,{" "}
          </>
        )}
        <code>{type}</code>
        {value !== null && `, ${length.toLocaleString("en")} characters`}
      </p>
      {written !== undefined && <p>{written} begins with this moment, which is what is copied and exported:</p>}
      {value === null ? (
        <p>This value is NULL: the database has no value here. That is different from an empty text.</p>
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
