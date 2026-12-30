import type { ApiClient } from "../api/client";
import type { Folder, VisitorEvent } from "../api/types";
import { useResource } from "../api/useResource";
import { isWithin, topFolder } from "./folders";
import type { ItemReference } from "./moving";

const namesOf = (events: readonly VisitorEvent[]) =>
  [...new Map(events.map(({ id, name }) => [id, name])).values()].join(", ");

/** The events that a dashboard loses in a folder. In a personal one, it has none for visitors. */
export const lostIn = (folders: readonly Folder[], events: SeenEvents, folderId: string): SeenEvents =>
  // Without the folders, nobody can say which ones stay.
  events === "unknown" || (events.length > 0 && folders.length === 0)
    ? "unknown"
    : events.filter((event) => !isWithin(folders, event.folder_id, folderId));

/** The events that visitors see on what somebody moves, or that Plotgres could not find out. */
export type SeenEvents = readonly VisitorEvent[] | "unknown";

const unknown =
  "Plotgres could not find out which events visitors see there. Visitors of public links and other sites may permanently lose some of them.";

/** Names what visitors stop to see, or is an empty text if that is nothing. */
export const describeLost = (events: SeenEvents) =>
  events === "unknown"
    ? unknown
    : events.length === 0
      ? ""
      : `Visitors of public links and other sites do not see ${events.length === 1 ? "this event" : "these events"} any more: ${namesOf(events)}.`;

/** The events that visitors see on the dashboards among some items, with one request for all of them. */
export async function eventsOnDashboards(api: ApiClient, items: readonly ItemReference[]): Promise<SeenEvents> {
  const dashboards = items.flatMap(({ kind, id }) => (kind === "dashboard" ? [{ kind, id }] : []));
  if (dashboards.length === 0) {
    return [];
  }
  try {
    return (
      await api.request<{ visitor_events: readonly VisitorEvent[] }>("/api/library/move/preview", {
        method: "POST",
        body: { items: dashboards },
      })
    ).visitor_events;
  } catch {
    return "unknown";
  }
}

/** Says before a folder moves what visitors stop to see on its dashboards. */
export function LostWithFolder({ folder, folders, to }: { folder: Folder; folders: readonly Folder[]; to: string }) {
  const { data, error } = useResource<{ visitor_events: readonly VisitorEvent[] }>(`/api/folders/${folder.id}/usage`);
  // What is inside of the folder goes along.
  const seen: SeenEvents =
    error !== undefined
      ? "unknown"
      : (data?.visitor_events ?? []).filter((event) => !isWithin(folders, folder.id, event.folder_id));
  const isThere = to === (folder.parent_id ?? topFolder);
  return isThere ? null : <LostEvents events={lostIn(folders, seen, to)} />;
}

export const LostEvents = ({ events }: { events: SeenEvents }) =>
  describeLost(events) === "" ? null : (
    <p>
      <strong>{describeLost(events)}</strong> Moving it back does not restore them. You have to select them again under
      Share.
    </p>
  );
