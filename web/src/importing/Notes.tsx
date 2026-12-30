import styles from "./ImportPage.module.css";
import type { Note } from "./report";

/** What a person should know about something, and what they can do about it. */
export function Notes({ notes }: { notes: readonly Note[] }) {
  return notes.length === 0 ? null : (
    <ul className={styles.notes}>
      {notes.map(({ text, todo }) => (
        <li key={text}>
          {text}
          {todo !== undefined && (
            <>
              {" "}
              <strong>{todo}</strong>
            </>
          )}
        </li>
      ))}
    </ul>
  );
}
