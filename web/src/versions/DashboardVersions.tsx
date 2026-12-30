import type { Dashboard } from "../api/types";
import { dashboardVersions } from "./kinds";
import type { DashboardContent } from "./types";
import { VersionsDialog } from "./VersionsDialog";

/** The versions of a dashboard, in a file of their own: most people only look at it, and never load this. */
export function DashboardVersions({
  dashboard: { id, name },
  ...props
}: {
  dashboard: Dashboard;
  open: boolean;
  onClose: () => void;
  onRestored: (restored: Dashboard) => void;
}) {
  return (
    <VersionsDialog<DashboardContent, Dashboard>
      {...props}
      path={`/api/dashboards/${id}`}
      name={name}
      kind={dashboardVersions}
    />
  );
}
