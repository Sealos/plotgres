import type { ReactNode } from "react";

import { topFolder } from "../app/folders";
import { EventsContext } from "../charts/events";
import styles from "./events.module.css";
import { useChartEvents } from "./useChartEvents";

/** What could not be shown of the events, below a chart or above the cards of a dashboard. */
export const EventNotes = ({ notes }: { notes: readonly string[] }) =>
  notes.length === 0 ? null : (
    <div role="note" aria-label="About the events" className={styles.notes}>
      {notes.map((note) => (
        <p key={note}>{note}</p>
      ))}
    </div>
  );

/** Gives the chart of a question its events. One that is not saved has those that are on every chart. */
export function WithEvents({ folderId = topFolder, children }: { folderId?: string | undefined; children: ReactNode }) {
  const { context, notes } = useChartEvents(folderId);
  return (
    <EventsContext value={context}>
      <EventNotes notes={notes} />
      {children}
    </EventsContext>
  );
}
