import type { ReactNode } from "react";

import { cx } from "./cx";
import styles from "./states.module.css";

interface StateProps {
  title: string;
  children?: ReactNode;
  /** What to do next. */
  action?: ReactNode;
}

/** Nothing to show yet. Says how to change that. */
export function EmptyState({ title, children, action }: StateProps) {
  return (
    <div className={styles.state}>
      <svg className={styles.axes} width="72" height="48" viewBox="0 0 72 48" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
        <path d="M8 2v44M2 40h68M4 10h4M4 20h4M4 30h4M22 40v4M36 40v4M50 40v4M64 40v4" />
      </svg>
      <h2>{title}</h2>
      {children !== undefined && <p>{children}</p>}
      {action !== undefined && <div className={styles.action}>{action}</div>}
    </div>
  );
}

/** Something failed. `requestId` lets an administrator find it in the server log. */
export function ErrorState({ title, children, action, requestId }: StateProps & { requestId?: string | undefined }) {
  return (
    <div role="alert" className={cx(styles.state, styles.error)}>
      <h2>{title}</h2>
      {children !== undefined && <p>{children}</p>}
      {requestId !== undefined && (
        <p className={styles.reference}>
          Request <code>{requestId}</code>
        </p>
      )}
      {action !== undefined && <div className={styles.action}>{action}</div>}
    </div>
  );
}

export function LoadingState({ children }: { children: string }) {
  return (
    <div role="status" className={cx(styles.state, styles.loading)}>
      <div className={styles.track} aria-hidden="true">
        <span />
      </div>
      <p>{children}</p>
    </div>
  );
}

export function Badge({
  tone = "neutral",
  children,
}: {
  tone?: "neutral" | "accent" | "success" | "warning" | "danger";
  children: ReactNode;
}) {
  return <span className={cx(styles.badge, tone !== "neutral" && styles[tone])}>{children}</span>;
}
