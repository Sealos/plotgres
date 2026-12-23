import { useResource } from "../api/useResource";
import type { DashboardReports } from "../reports/types";
import { useSession } from "../session/session";

/** What is deleted with a dashboard. Only administrators know how many reports of others there are. */
export function LostWithDashboard({ id }: { id: string }) {
  const { user } = useSession();
  return user.role === "administrator" ? <Counted id={id} /> : <Lost />;
}

function Counted({ id }: { id: string }) {
  const { data } = useResource<DashboardReports>(`/api/dashboards/${id}/reports`);
  return <Lost reports={data?.reports.length} />;
}

function Lost({ reports }: { reports?: number | undefined }) {
  const lost = reports === 0
    ? "The arrangement and its texts are lost"
    : `The arrangement, its texts and its ${reports === undefined ? "reports" : reports === 1 ? "1 report" : `${String(reports)} reports`} are lost`;
  return <p>{`Its questions stay. ${lost}, which cannot be undone.`}</p>;
}
