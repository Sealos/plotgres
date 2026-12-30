import { useEffect, useState } from "react";

import styles from "./secondFactor.module.css";

/** A QR code, made in the browser: what it says must not reach anybody else. Nothing until it is there. */
export function QrCode({ text, label }: { text: string; label: string }) {
  const [rows, setRows] = useState<readonly (readonly boolean[])[]>();
  useEffect(() => {
    let isCurrent = true;
    // Few people need it, so it is not in what everyone loads. Without it, the text beside it does the same.
    import("uqr").then(
      ({ encode }) => {
        if (isCurrent) {
          setRows(encode(text, { ecc: "M", border: 4 }).data);
        }
      },
      () => undefined,
    );
    return () => {
      isCurrent = false;
    };
  }, [text]);
  if (rows === undefined) {
    return <div className={styles.qr} />;
  }
  const path = rows
    .map((row, y) => row.map((isDark, x) => (isDark ? `M${String(x)} ${String(y)}h1v1h-1z` : "")).join(""))
    .join("");
  return (
    <svg
      className={styles.qr}
      viewBox={`0 0 ${String(rows.length)} ${String(rows.length)}`}
      role="img"
      aria-label={label}
      shapeRendering="crispEdges"
    >
      <path d={path} />
    </svg>
  );
}
