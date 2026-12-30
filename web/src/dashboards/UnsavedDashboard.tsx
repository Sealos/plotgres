import { useState } from "react";

import { describeError } from "../api/failures";
import type { Dashboard, Named } from "../api/types";
import { personalFolder } from "../app/folders";
import { usePageNavigate } from "../app/late";
import { addressOf, useNamed } from "../app/pages";
import { recentKey } from "../app/recent";
import { noteLostTags } from "../app/TagsField";
import { UnsavedWork } from "../app/UnsavedWork";
import { draftNames, dropDraft, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { Button, useToast } from "../ui";
import { rebase, rebaseFilters, toDashboardInput } from "./cards";
import { fitAll } from "./filters";
import { type DashboardDraft, dashboardDraftName, dashboardOfDraft, parseDashboardDraft } from "./draft";

/** Everything that a person can have written on a dashboard. */
const textOf = ({ details, cards }: DashboardDraft) =>
  [
    details.name,
    details.description,
    ...(details.filters ?? []).map(({ label }) => label),
    ...(details.tabs ?? []).map(({ name }) => name),
    ...cards.map(({ title = "", body = "" }) => [title, body].filter((text) => text !== "").join("\n")),
  ]
    .filter((text) => text !== "")
    .join("\n\n");

/**
 * Offers the unsaved changes of a dashboard that cannot be edited any more, because it was
 * deleted or because of what this person may do now. Shows nothing if there are none.
 */
export function UnsavedDashboard({ id }: { id: string }) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const toast = useToast();
  const name = dashboardDraftName(id);
  const [draft, setDraft] = useState(() => parseDashboardDraft(readDraft(user.id, name)));
  const [pending, setPending] = useState(false);
  if (draft === undefined) {
    return null;
  }
  const canEdit = user.role !== "viewer";

  async function saveAsNew({ details, cards }: DashboardDraft) {
    setPending(true);
    try {
      // The server refuses all of it if one question is gone.
      const asked = cards.flatMap(({ question }) => question ?? []);
      const { items } =
        asked.length === 0
          ? { items: [] }
          : await api.request<{ items: readonly Named[] }>(
              addressOf({ items: asked.map(({ id: of }) => ({ kind: "question", id: of })), limit: 200 }),
            );
      const known = new Set(items.map((question) => question.id));
      // None of the cards is on the new dashboard yet.
      const all = rebase(cards, { cards: [] });
      const kept = all.filter(
        ({ kind, question }) => kind === "text" || (question !== undefined && known.has(question.id)),
      );
      // The questions can have changed since, and a filter that does not fit is refused.
      const filters = rebaseFilters(details, { filters: [] });
      const fitting = await fitAll(api, kept, filters, user.id);
      const created = await api.request<Dashboard>("/api/dashboards", {
        method: "POST", // It could have been private, so it is until somebody shares it.
        body: toDashboardInput({ ...details, filters, known: [], folder_id: personalFolder }, fitting.cards, 0),
      });
      dropDraft(user.id, name, draft);
      const lost = cards.length - kept.length;
      const lostTags = noteLostTags(details.tags, created.tags);
      const note =
        lost === 0
          ? ""
          : ` Without ${lost === 1 ? "a card" : `${String(lost)} cards`} whose question is gone or not yours to see.`;
      toast(
        "success",
        `${created.name} was saved as a new dashboard, in your personal folder.${note}${fitting.note}${lostTags}`,
      );
      await navigate(`/dashboards/${created.id}`);
    } catch (error) {
      toast("error", `The dashboard was not saved. ${describeError(error)}`);
      setPending(false);
    }
  }

  return (
    <UnsavedWork
      title={`Your unsaved changes of ${draft.details.name}`}
      explanation={
        <>
          This dashboard was deleted, or you cannot change it any more. If it is in the archive, restore it to continue.{" "}
          {canEdit ? "You can save what you made as a new dashboard." : "Copy the texts that you want to keep."}
        </>
      }
      text={textOf(draft)}
      textLabel="Texts"
      action={
        canEdit && (
          <Button
            pending={pending}
            onClick={() => {
              void saveAsNew(draft);
            }}
          >
            Save as a new dashboard
          </Button>
        )
      }
      onDiscard={() => {
        writeDraft(user.id, name, undefined);
        setDraft(undefined);
      }}
    />
  );
}

/** The unsaved changes that no entry in the list of dashboards leads to. */
export function UnlistedDashboards() {
  const { user } = useSession();
  const ids = draftNames(user.id).flatMap((name) => dashboardOfDraft(name) ?? []);
  const find = useNamed(ids.map((id) => recentKey("dashboards", id)));
  // Someone who may not edit cannot reach any of them.
  return ids
    .filter((id) => user.role === "viewer" || find(recentKey("dashboards", id)) === null)
    .map((id) => <UnsavedDashboard key={id} id={id} />);
}
