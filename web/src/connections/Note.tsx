import type { ReactNode } from "react";

import { Icon } from "../ui";
import styles from "./Note.module.css";

/** Something about a connection that an administrator should know, and what they can do about it. */
export function Note({
  tone,
  title,
  actions,
  children,
}: {
  tone: "warning" | "danger";
  title: string;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className={styles.note} data-tone={tone}>
      <Icon name={tone === "danger" ? "error" : "warning"} />
      <div>
        <h2>{title}</h2>
        <p>{children}</p>
        {actions !== undefined && <div className={styles.actions}>{actions}</div>}
      </div>
    </div>
  );
}
