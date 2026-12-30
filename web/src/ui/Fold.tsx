import { type ReactNode, useState } from "react";

import styles from "./Fold.module.css";

interface FoldProps {
  title: string;
  /** Beside the title, such as a badge that must be seen while it is closed. */
  state?: ReactNode;
  /** Whether it starts open, for what is not as it is for most people. */
  open?: boolean;
  children: ReactNode;
}

/** What few people need, behind its title. A Form opens it if something in it is wrong. */
export function Fold({ title, state, open = false, children }: FoldProps) {
  // Only at first: afterwards the person decides.
  const [initiallyOpen] = useState(open);
  return (
    <details className={styles.fold} open={initiallyOpen}>
      <summary>
        {title}
        {state}
      </summary>
      <div className={styles.content}>{children}</div>
    </details>
  );
}
