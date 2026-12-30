import { type ReactNode, useEffect, useRef } from "react";

import { Logo } from "../shell/Logo";
import styles from "./EntryLayout.module.css";

interface EntryLayoutProps {
  title: string;
  description?: ReactNode;
  /** Moves the focus to the title, when this replaces what had it. */
  focusTitle?: boolean;
  children: ReactNode;
}

/** The frame of screens before signing in: the content stands where two axes meet. */
export function EntryLayout({ title, description, focusTitle = false, children }: EntryLayoutProps) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (focusTitle) {
      heading.current?.focus();
    }
  }, [focusTitle, title]);
  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <Logo size={28} />
      </header>
      <main className={styles.main}>
        <h1 ref={heading} tabIndex={focusTitle ? -1 : undefined}>
          {title}
        </h1>
        {description !== undefined && <p className={styles.description}>{description}</p>}
        {children}
      </main>
      <Ticks />
    </div>
  );
}

function Ticks() {
  return (
    <>
      <svg aria-hidden="true" className={styles.vertical}>
        <pattern id="ticks-y" width="8" height="40" patternUnits="userSpaceOnUse">
          <path d="M0 .5h8" stroke="currentColor" />
        </pattern>
        <rect width="8" height="100%" fill="url(#ticks-y)" />
      </svg>
      <svg aria-hidden="true" className={styles.horizontal}>
        <pattern id="ticks-x" width="40" height="8" patternUnits="userSpaceOnUse">
          <path d="M39.5 0v8" stroke="currentColor" />
        </pattern>
        <rect width="100%" height="8" fill="url(#ticks-x)" />
      </svg>
    </>
  );
}
