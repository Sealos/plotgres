import { type ReactNode, type Ref, useId } from "react";

import { useSection } from "./sectionsContext";
import styles from "./PageSection.module.css";

interface PageSectionProps {
  title: string;
  description?: ReactNode;
  /** Can receive the focus when the button that had it goes away. */
  ref?: Ref<HTMLElement>;
  /** For links to it, and for the list of sections if the page has one. */
  id?: string;
  children: ReactNode;
}

/** One of several things that a page is about, with its title beside it if there is room. */
export function PageSection({ title, description, ref, id: anchor, children }: PageSectionProps) {
  const id = useId();
  useSection(anchor, title);
  return (
    <section ref={ref} id={anchor} tabIndex={-1} aria-labelledby={id} className={styles.section}>
      <div>
        <h2 id={id}>{title}</h2>
        {description !== undefined && <p className={styles.description}>{description}</p>}
      </div>
      <div className={styles.content}>{children}</div>
    </section>
  );
}
