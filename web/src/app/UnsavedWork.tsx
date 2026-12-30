import type { ReactNode } from "react";

import { Button } from "../ui";
import styles from "./UnsavedWork.module.css";

interface UnsavedWorkProps {
  title: string;
  /** Why it has no page any more, and what can be done with it. */
  explanation: ReactNode;
  /** What to copy, and what it is. */
  text: ReactNode;
  textLabel: string;
  /** Such as a button that saves it as something new. */
  action?: ReactNode;
  onDiscard: () => void;
}

/** Offers what a person wrote for something that they cannot open for writing any more. */
export function UnsavedWork({ title, explanation, text, textLabel, action, onDiscard }: UnsavedWorkProps) {
  return (
    <section className={styles.unsaved} aria-label={title}>
      <h2>{title}</h2>
      <p>{explanation}</p>
      {/* Reachable with the keyboard, because it can be longer than its place. */}
      <pre tabIndex={0} role="group" aria-label={textLabel}>
        {text}
      </pre>
      <div className={styles.actions}>
        {action}
        <Button variant="quiet" onClick={onDiscard}>
          Discard it
        </Button>
      </div>
    </section>
  );
}
