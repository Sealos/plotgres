import type { EditedCard, EditedDetails } from "./cards";

/** The unsaved changes of a dashboard, as the session storage keeps them. */
export interface DashboardDraft {
  details: EditedDetails;
  cards: readonly EditedCard[];
  /** The version that was changed. */
  version: number;
}

const prefix = "dashboard.";

export const dashboardDraftName = (id: string) => `${prefix}${id}`;

/** The id of the dashboard, or undefined if a draft is not of one. */
export const dashboardOfDraft = (name: string) => (name.startsWith(prefix) ? name.slice(prefix.length) : undefined);

/** Without the SQL and the definitions of the questions, which nobody changes here. */
export const toDashboardDraft = (
  details: EditedDetails,
  cards: readonly EditedCard[],
  version: number,
): DashboardDraft => ({
  details,
  version,
  cards: cards.map(({ question, ...card }) => {
    if (question === undefined) {
      return card;
    }
    const shown = { ...question };
    delete shown.sql;
    delete shown.definition;
    return { ...card, question: shown };
  }),
});

/** Reads what drafts.ts kept. It may come from an older version of this app. */
export function parseDashboardDraft(stored: unknown): DashboardDraft | undefined {
  if (typeof stored !== "object" || stored === null) {
    return undefined;
  }
  const { details, cards, version } = stored as Partial<DashboardDraft>;
  const valid =
    typeof details?.name === "string" &&
    typeof version === "number" &&
    Array.isArray(cards) &&
    (details.filters === undefined || Array.isArray(details.filters)) &&
    (details.tabs === undefined || Array.isArray(details.tabs));
  return valid &&
    cards.every((card: Partial<EditedCard>) => typeof card.key === "string" && typeof card.place === "object")
    ? (stored as DashboardDraft)
    : undefined;
}
