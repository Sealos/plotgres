import type { Dashboard } from "../api/types";
import { useResource } from "../api/useResource";
import { personalFolder } from "../app/folders";
import { Checkbox } from "../ui";
import styles from "./events.module.css";
import { drawnEventsPath, type EventList } from "./types";
import { whenOf } from "./words";

/** As many as the server lets a link show. */
const mostOutside = 200;

/** The events that somebody could show to people without an account, for a form in which they decide it. */
export function useEventsForVisitors({ folder_id: folderId, hide_events: hidden = false }: Dashboard) {
  const list = useResource<EventList>(hidden ? undefined : drawnEventsPath(folderId));
  // What is private, or comes from a question, never gets to visitors.
  const all = (list.data?.events ?? []).filter((event) => event.folder_id !== personalFolder);
  const events = all.slice(0, mostOutside);
  return { /** Whether it is known which ones there are. */ isKnown: list.data !== undefined, events, isCut: all.length > events.length, hasQuestions: (list.data?.questions.length ?? 0) > 0, reload: list.reload };
}

/** Asks whether visitors see events, and names exactly those. The form sends the identifiers of those, so that nobody shows what they could not read. */
export function EventsForVisitors({ offered: { events, isCut, hasQuestions }, checked, onChange }: {
  offered: ReturnType<typeof useEventsForVisitors>;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  if (events.length === 0) {
    return null;
  }
  return (
    <>
      <Checkbox
        name="showEvents"
        checked={checked}
        onChange={({ target }) => { onChange(target.checked); }}
        label="Visitors may see events"
        hint={`${events.length === 1 ? "The event" : `The ${String(events.length)} events`} that charts over time can show here, and no later ones.${hasQuestions ? " Events from questions are never shown to visitors." : ""}`}
      />
      {checked && (
        <div>
          <p><strong>Visitors can read {events.length === 1 ? "this event" : "all of these events"}</strong>, even those outside of the times that the charts show:{isCut && ` Only the latest ${String(events.length)} can be chosen.`}</p>
          <ul className={styles.chosen} aria-label="Events that visitors see" tabIndex={0}>
            {events.map((event) => <li key={event.id}>{whenOf(event)}: <strong>{event.name}</strong>{event.description !== "" && `, ${event.description}`}</li>)}
          </ul>
        </div>
      )}
    </>
  );
}
