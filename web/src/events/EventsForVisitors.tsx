import { useState } from "react";

import type { Dashboard } from "../api/types";
import { useResource } from "../api/useResource";
import { personalFolder } from "../app/folders";
import type { ChartEvent } from "../charts/events";
import { Checkbox } from "../ui";
import styles from "./events.module.css";
import { type ChosenEvent, drawnEventsPath, type EventList, type ReadEvent, type WrittenEvent } from "./types";
import { whenOf } from "./words";

/** As many as the server lets a link show. */
const mostOutside = 200;

const none: readonly ChosenEvent[] = [];

/** Whatever a program sends, it takes no place from what people wrote. Programs take turns, so none of them takes all places either. */
function fairly(events: readonly WrittenEvent[]): readonly WrittenEvent[] {
  const sent = new Map<string, number>();
  const turnOf = ({ by_program: isSent, author }: WrittenEvent) => {
    const turn = isSent === true ? (sent.get(author.id) ?? 0) + 1 : 0;
    sent.set(author.id, turn);
    return turn;
  };
  return events
    .map((event) => ({ event, turn: turnOf(event) }))
    .sort((a, b) => a.turn - b.turn)
    .map(({ event }) => event);
}

/**
 * Which events people without an account see, for a form in which somebody decides it. `chosen` are those that they see
 * already. These stay with every other change of the form, and what was written since is only added on request. The data can
 * change while the form is open, so only what somebody pressed says what they want, and only for what they saw then.
 */
export function useEventsForVisitors({ folder_id: folderId, hide_events: hidden = false }: Dashboard, chosen = none) {
  const list = useResource<EventList>(hidden ? undefined : drawnEventsPath(folderId));
  /** What somebody pressed: to show none, or to show what was listed as new. Nothing of it means that all stays as it is. */
  const [pressed, setPressed] = useState<{ wants: "none" } | { wants: "listed"; list: string }>();
  /** What visitors saw when the form was opened. */
  const [before] = useState(chosen);
  // What is private, or comes from a question, never gets to visitors.
  const open = (list.data?.events ?? []).filter(
    (event) => event.folder_id !== personalFolder && !chosen.some(({ id }) => id === event.id),
  );
  const all = fairly(open);
  // One that is chosen never makes room for a new one.
  const fresh = all.slice(0, Math.max(mostOutside - chosen.length, 0));
  const hasChosen = chosen.length > 0;
  const listed = JSON.stringify([chosen.map(({ id }) => id), fresh.map(({ id, updated_at }) => [id, updated_at])]);
  /** Whether what is on the screen is still what they said yes to. Otherwise they have to look at it again. */
  const adds = pressed?.wants === "listed" && pressed.list === listed;
  const isOutdated = pressed?.wants === "listed" && !adds;
  const isOn = pressed?.wants === "none" ? false : hasChosen || adds;
  const setAdds = (on: boolean) => {
    setPressed(on ? { wants: "listed", list: listed } : undefined);
  };
  const setIsOn = (on: boolean) => {
    if (hasChosen) {
      setPressed(on ? undefined : { wants: "none" });
    } else {
      setAdds(on);
    }
  };
  const ended = before.filter(({ id }) => !chosen.some((event) => event.id === id));
  /**
   * The part of the request about events: of each new one also which text was on the screen, so that no other one is
   * published. If nobody pressed anything here, it is empty, and the server keeps what it has.
   */
  const sent = (): { events?: readonly ReadEvent[] } =>
    pressed?.wants === "none"
      ? { events: [] }
      : adds
        ? {
            events: [...chosen.map(({ id }) => ({ id })), ...fresh.map(({ id, updated_at }) => ({ id, updated_at }))],
          }
        : {};
  return {
    ended,
    isOutdated,
    chosen,
    fresh,
    isCut: all.length > fresh.length,
    hasQuestions: (list.data?.questions.length ?? 0) > 0,
    isOn,
    setIsOn,
    adds,
    setAdds,
    sent,
    reload: list.reload,
  };
}

const Names = ({
  label,
  events,
}: {
  label: string;
  events: readonly (Pick<ChartEvent, "name" | "description" | "day" | "at"> & { id: string })[];
}) => (
  <ul className={styles.chosen} aria-label={label} tabIndex={0}>
    {events.map((event) => (
      <li key={event.id}>
        {whenOf(event)}: <strong>{event.name}</strong>
        {event.description !== "" && `, ${event.description}`}
      </li>
    ))}
  </ul>
);

const count = (events: readonly unknown[]) => (events.length === 1 ? "1 event" : `${String(events.length)} events`);

/** Asks whether visitors see events, and names exactly those. */
export function EventsForVisitors({
  choice: { ended, isOutdated, chosen, fresh, isCut, hasQuestions, isOn, setIsOn, adds, setAdds },
}: {
  choice: ReturnType<typeof useEventsForVisitors>;
}) {
  const changed = (
    <div role="status">
      {ended.length > 0 && (
        <p>
          <strong>
            Visitors do not see {ended.length === 1 ? "this event" : "these events"} any more:{" "}
            {ended.map(({ name }) => name).join(", ")}.
          </strong>{" "}
          Somebody moved, deleted or removed {ended.length === 1 ? "it" : "them"} since you opened this.
        </p>
      )}
      {isOutdated && (
        <p>
          <strong>The events changed since you chose them.</strong> Read them again, and choose them once more.
        </p>
      )}
    </div>
  );
  if (chosen.length + fresh.length === 0) {
    return changed;
  }
  const isNew = chosen.length === 0;
  const cut = isCut
    ? ` Visitors can see at most ${String(mostOutside)} events, so not all are here: first those that people wrote, then the latest of each program.`
    : "";
  return (
    <>
      {changed}
      <Checkbox
        name="showEvents"
        checked={isOn}
        onChange={({ target }) => {
          setIsOn(target.checked);
        }}
        label="Visitors may see events"
        hint={`${isNew ? `The ${count(fresh)} that charts over time can show here, and no later ones.` : `The ${count(chosen)} that someone chose.`}${hasQuestions ? " Events from questions are never shown to visitors." : ""}`}
      />
      {isOn && (
        <div>
          <p>
            <strong>
              Visitors can read {(isNew ? fresh : chosen).length === 1 ? "this event" : "all of these events"}
            </strong>
            , even those outside of the times that the charts show:{isNew && cut}
          </p>
          <Names label="Events that visitors see" events={isNew ? fresh : chosen} />
        </div>
      )}
      {isOn && !isNew && fresh.length > 0 && (
        <div>
          <Checkbox
            name="addEvents"
            checked={adds}
            onChange={({ target }) => {
              setAdds(target.checked);
            }}
            label={`Show ${count(fresh)} more`}
            hint={`Visitors do not see ${fresh.length === 1 ? "it" : "them"} yet. Read ${fresh.length === 1 ? "it" : "them"} first.${cut}`}
          />
          <Names label="Events that visitors do not see" events={fresh} />
        </div>
      )}
      {isOn && !isNew && fresh.length === 0 && isCut && (
        <p>Visitors see {mostOutside} events, which is the most. No others can be added.</p>
      )}
    </>
  );
}
