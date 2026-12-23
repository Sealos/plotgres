import { compareDashboards, lostCards } from "./dashboard";
import { compareQuestions } from "./question";
import type { DashboardContent, QuestionContent } from "./types";
import type { VersionedKind } from "./VersionsDialog";

export const questionVersions: VersionedKind<QuestionContent> = {
  differences: compareQuestions,
  textOf: ({ sql }) => (sql === undefined ? undefined : { name: "SQL", text: sql }),
};

export const dashboardVersions: VersionedKind<DashboardContent> = { differences: compareDashboards, losses: lostCards };
