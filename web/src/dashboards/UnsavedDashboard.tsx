import { useState } from "react";

import { describeError } from "../api/failures";
import type { Dashboard, Question, QuestionSummary } from "../api/types";
import { usePageNavigate } from "../app/late";
import { UnsavedWork } from "../app/UnsavedWork";
import { draftNames, dropDraft, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { Button, useToast } from "../ui";
import { rebase, toDashboardInput } from "./cards";
import { withFitting } from "./filters";
import { type DashboardDraft, dashboardDraftName, dashboardOfDraft, parseDashboardDraft } from "./draft";

/** Everything that a person can have written on a dashboard. */
const textOf = ({ details, cards }: DashboardDraft) =>
  [details.name, details.description, ...(details.filters ?? []).map(({ label }) => label), ...cards.map(({ title = "", body = "" }) => [title, body].filter((text) => text !== "").join("\n"))]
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
      const { questions } = await api.request<{ questions: readonly QuestionSummary[] }>("/api/questions");
      const known = new Set(questions.map((question) => question.id));
      // None of the cards is on the new dashboard yet.
      const all = rebase(cards, { cards: [] });
      const kept = all.filter(({ kind, question }) => kind === "text" || (question !== undefined && known.has(question.id)));
      // The questions can have changed since, and a filter that does not fit is refused.
      const fitting = await Promise.all(kept.map(async (card) =>
        card.question === undefined || (card.mappings ?? []).length === 0
          ? card
          : withFitting({ ...card, question: await api.request<Question>(`/api/questions/${card.question.id}`) }, details.filters ?? [])));
      const created = await api.request<Dashboard>("/api/dashboards", { method: "POST", body: toDashboardInput(details, fitting, 0) });
      dropDraft(user.id, name, draft);
      const lost = cards.length - kept.length;
      const note = lost === 0 ? "" : ` Without ${lost === 1 ? "a card" : `${String(lost)} cards`} whose question is gone or not yours to see.`;
      toast("success", `${created.name} was saved as a new dashboard.${note}`);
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
          This dashboard was deleted, or you may not change it any more.{" "}
          {canEdit ? "You can save what you made as a new dashboard." : "Copy the texts that you want to keep."}
        </>
      }
      text={textOf(draft)}
      textLabel="Texts"
      action={canEdit && <Button pending={pending} onClick={() => { void saveAsNew(draft); }}>Save as a new dashboard</Button>}
      onDiscard={() => {
        writeDraft(user.id, name, undefined);
        setDraft(undefined);
      }}
    />
  );
}

/** The unsaved changes that no entry in the list of dashboards leads to. */
export function UnlistedDashboards({ listed }: { listed: readonly { id: string }[] }) {
  const { user } = useSession();
  // Someone who may not edit cannot reach any of them.
  const reachable = new Set(user.role === "viewer" ? [] : listed.map(({ id }) => id));
  return draftNames(user.id)
    .map(dashboardOfDraft)
    .filter((id) => id !== undefined && !reachable.has(id))
    .map((id) => <UnsavedDashboard key={id} id={id ?? ""} />);
}
