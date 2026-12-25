import { useState } from "react";

import type { Dashboard } from "../api/types";
import { useResource } from "../api/useResource";
import { personalFolder } from "../app/folders";
import type { ChartEvent } from "../charts/events";
import { Checkbox } from "../ui";
import styles from "./events.module.css";
import { type ChosenEvent, drawnEventsPath, type EventList, type ReadEvent } from "./types";
import { whenOf } from "./words";

/** As many as the server lets a link show. */
const mostOutside = 200;

const none: readonly ChosenEvent[] = [];

/**
 * Which events people without an account see, for a form in which somebody decides it. `chosen` are those that they see
 * already. These stay with every other change of the form, and what was written since is only added on request.
 */
export function useEventsForVisitors({ folder_id: folderId, hide_events: hidden = false }: Dashboard, chosen = none) {
  const list = useResource<EventList>(hidden ? undefined : drawnEventsPath(folderId));
  const [isOn, setIsOn] = useState(chosen.length > 0);
  const [adds, setAdds] = useState(false);
  // What is private, or comes from a question, never gets to visitors.
  const all = (list.data?.events ?? []).filter((event) => event.folder_id !== personalFolder && !chosen.some(({ id }) => id === event.id));
  // One that is chosen never makes room for a new one.
  const fresh = all.slice(0, Math.max(mostOutside - chosen.length, 0));
  const wasOn = chosen.length > 0;
  /**
   * The part of the request about events: of each new one also which text was on the screen, so that no other one is
   * published. If nobody changed anything here, it is empty, and the server keeps what it has.
   */
  const sent = (): { events?: readonly ReadEvent[] } => (isOn === wasOn && !(isOn && adds) ? {} : {
    events: !isOn ? [] : [...chosen.map(({ id }) => ({ id })), ...(!wasOn || adds ? fresh.map(({ id, updated_at }) => ({ id, updated_at })) : [])],
  });
  return { chosen, fresh, isCut: all.length > fresh.length, hasQuestions: (list.data?.questions.length ?? 0) > 0, isOn, setIsOn, adds, setAdds, sent, reload: list.reload };
}

const Names = ({ label, events }: { label: string; events: readonly (Pick<ChartEvent, "name" | "description" | "day" | "at"> & { id: string })[] }) => (
  <ul className={styles.chosen} aria-label={label} tabIndex={0}>
    {events.map((event) => <li key={event.id}>{whenOf(event)}: <strong>{event.name}</strong>{event.description !== "" && `, ${event.description}`}</li>)}
  </ul>
);

const count = (events: readonly unknown[]) => (events.length === 1 ? "1 event" : `${String(events.length)} events`);

/** Asks whether visitors see events, and names exactly those. */
export function EventsForVisitors({ choice: { chosen, fresh, isCut, hasQuestions, isOn, setIsOn, adds, setAdds } }: { choice: ReturnType<typeof useEventsForVisitors> }) {
  if (chosen.length + fresh.length === 0) {
    return null;
  }
  const isNew = chosen.length === 0;
  const cut = isCut ? ` Visitors can see at most ${String(mostOutside)} events, so only the latest are here.` : "";
  return (
    <>
      <Checkbox
        name="showEvents"
        checked={isOn}
        onChange={({ target }) => { setIsOn(target.checked); }}
        label="Visitors may see events"
        hint={`${isNew ? `The ${count(fresh)} that charts over time can show here, and no later ones.` : `The ${count(chosen)} that somebody chose.`}${hasQuestions ? " Events from questions are never shown to visitors." : ""}`}
      />
      {isOn && (
        <div>
          <p><strong>Visitors can read {(isNew ? fresh : chosen).length === 1 ? "this event" : "all of these events"}</strong>, even those outside of the times that the charts show:{isNew && cut}</p>
          <Names label="Events that visitors see" events={isNew ? fresh : chosen} />
        </div>
      )}
      {isOn && !isNew && fresh.length > 0 && (
        <div>
          <Checkbox
            name="addEvents"
            checked={adds}
            onChange={({ target }) => { setAdds(target.checked); }}
            label={`Show ${count(fresh)} more`}
            hint={`Visitors do not see ${fresh.length === 1 ? "it" : "them"} yet. Read ${fresh.length === 1 ? "it" : "them"} first.${cut}`}
          />
          <Names label="Events that visitors do not see" events={fresh} />
        </div>
      )}
      {isOn && !isNew && fresh.length === 0 && isCut && <p>Visitors see {mostOutside} events, which is the most. No others can be added.</p>}
    </>
  );
}
