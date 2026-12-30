import type { CSSProperties, ReactNode } from "react";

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

const sizes = {
  rows: ["38%", "62%", "47%", "71%", "54%", "33%", "58%", "44%"],
  bars: ["42%", "58%", "50%", "71%", "64%", "83%", "76%", "92%"],
};

/** The outline of a list or of a chart, at the place where it will be. */
export function Skeleton({ shape }: { shape: keyof typeof sizes }) {
  return (
    <div aria-hidden="true" className={cx(styles.skeleton, styles[shape])}>
      {sizes[shape].map((size) => (
        <span key={size} style={{ "--size": size } as CSSProperties} />
      ))}
    </div>
  );
}

/** Says what is awaited to screen readers, and shows its outline. With `visible`, everyone reads why it takes long. */
export function LoadingState({
  children,
  shape = "rows",
  visible = false,
}: {
  children: string;
  shape?: keyof typeof sizes;
  visible?: boolean;
}) {
  return (
    <div role="status" className={styles.loading}>
      <span className={visible ? styles.reason : "visually-hidden"}>{children}</span>
      <Skeleton shape={shape} />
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
