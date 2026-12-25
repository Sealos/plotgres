import { useMemo } from "react";

import type { ApiClient } from "../api/client";
import type { DashboardUsage, Folder, VisitorEvent } from "../api/types";
import { useResource } from "../api/useResource";
import { isWithin } from "../app/folders";
import type { ItemReference } from "../app/moving";

/** More dashboards at once are not asked for one by one. */
const mostAsked = 20;

const namesOf = (events: readonly VisitorEvent[]) => [...new Map(events.map(({ id, name }) => [id, name])).values()].join(", ");

/** The events that a dashboard loses in a folder. In a personal one, it has none for visitors. */
export const lostIn = (folders: readonly Folder[], events: readonly VisitorEvent[] | null | undefined, folderId: string) =>
  (events ?? []).filter((event) => !isWithin(folders, event.folder_id, folderId));

/** Names what visitors stop to see, or is an empty text. */
export const describeLost = (events: readonly VisitorEvent[]) =>
  events.length === 0 ? "" : `Visitors of public links and other sites do not see ${events.length === 1 ? "this event" : "these events"} any more: ${namesOf(events)}.`;

/** What the server knows about the dashboards among some items. If it does not answer, nothing is said. */
export async function eventsOnDashboards(api: ApiClient, items: readonly ItemReference[]): Promise<readonly VisitorEvent[]> {
  const dashboards = items.filter(({ kind }) => kind === "dashboard");
  if (dashboards.length > mostAsked) {
    return [];
  }
  const all = await Promise.all(dashboards.map(({ id }) => api.request<DashboardUsage>(`/api/dashboards/${id}/usage`).catch(() => undefined)));
  return all.flatMap((usage) => usage?.visitor_events ?? []);
}

/** Says before a folder moves what visitors stop to see on its dashboards. What is inside of it goes along. */
export function LostWithFolder({ folder, folders, to }: { folder: Folder; folders: readonly Folder[]; to: string }) {
  const { data } = useResource<{ visitor_events: readonly VisitorEvent[] }>(`/api/folders/${folder.id}/usage`);
  const lost = useMemo(() => lostIn(folders, data?.visitor_events, to).filter((event) => !isWithin(folders, folder.id, event.folder_id)), [folders, data, to, folder]);
  return <LostEvents events={lost} />;
}

export const LostEvents = ({ events }: { events: readonly VisitorEvent[] }) => events.length === 0 ? null : (
  <p><strong>{describeLost(events)}</strong> Moving it back does not show them again. Choose them anew then, under Share.</p>
);
