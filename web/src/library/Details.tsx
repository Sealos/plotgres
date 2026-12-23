import { Link } from "react-router";

import type { Dashboard, DashboardUsage, Named, Question, QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";
import { nameOfFolder } from "../app/folders";
import { useFolders } from "../app/library";
import type { Chosen } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import styles from "./Details.module.css";

const plural = (count: number, one: string) => (count === 1 ? `1 ${one}` : `${String(count)} ${one}s`);

/** Alerts or reports, by the names of those that the person may see, and how many others there are. */
function Scheduled({ kind, mine, others, onClose }: { kind: "alert" | "report"; mine: readonly Named[]; others: number; onClose: () => void }) {
  return (
    <>
      <dt>{kind === "alert" ? "Alerts" : "Reports"}</dt>
      <dd>
        {mine.length === 0 && others === 0 ? "None that you can see" : (
          <ul>
            {mine.map(({ id, name }) => <li key={id}><Link to={`/${kind}s`} onClick={onClose}>{name}</Link></li>)}
            {others > 0 && <li>{`${plural(others, kind)} of other people`}</li>}
          </ul>
        )}
      </dd>
    </>
  );
}

/** Whose something is, who changed it last, and where it is used. */
export function Details({ item: { kind, id }, onClose }: { item: Chosen; onClose: () => void }) {
  const whole = useResource<Question | Dashboard>(`/api/${kind}s/${id}`);
  const usage = useResource<QuestionUsage>(kind === "question" ? `/api/questions/${id}/usage` : undefined);
  const dashboardUsage = useResource<DashboardUsage>(kind === "dashboard" ? `/api/dashboards/${id}/usage` : undefined);
  const { folders } = useFolders();
  return (
    <ResourceView resource={whole} loading="Loading the details" failed="The details could not be loaded">
      {(item) => (
        <dl className={styles.details}>
          {item.description !== "" && <><dt>Description</dt><dd>{item.description}</dd></>}
          <dt>Owner</dt>
          <dd>{item.owner.name}</dd>
          <dt>Author</dt>
          <dd>{item.created_by.name}</dd>
          <dt>Last change</dt>
          <dd><TimeAgo time={item.updated_at} />{item.updated_by != null && ` by ${item.updated_by.name}`}</dd>
          <dt>Folder</dt>
          <dd>{nameOfFolder(folders, item.folder_id)}</dd>
          {item.tags.length > 0 && <><dt>Tags</dt><dd>{item.tags.join(", ")}</dd></>}
          {"connection" in item && <><dt>Connection</dt><dd>{item.connection.name}</dd></>}
          {kind === "question" && (
            <>
              <dt>Used on</dt>
              <dd>
                {usage.data === undefined ? (usage.error?.message ?? "Looking") : usage.data.dashboards.length === 0 ? "No dashboard that you can see" : (
                  <ul>
                    {usage.data.dashboards.map((dashboard) => <li key={dashboard.id}><Link to={`/dashboards/${dashboard.id}`} onClick={onClose}>{dashboard.name}</Link></li>)}
                  </ul>
                )}
              </dd>
              {usage.data !== undefined && <Scheduled kind="alert" mine={usage.data.alerts} others={usage.data.other_alerts} onClose={onClose} />}
            </>
          )}
          {dashboardUsage.data !== undefined && <Scheduled kind="report" mine={dashboardUsage.data.reports} others={dashboardUsage.data.other_reports} onClose={onClose} />}
          {dashboardUsage.data !== undefined && dashboardUsage.data.public_links > 0 && <><dt>Public links</dt><dd>{`${String(dashboardUsage.data.public_links)}, which stop if it becomes private`}</dd></>}
          {dashboardUsage.error !== undefined && <><dt>Reports</dt><dd>{dashboardUsage.error.message}</dd></>}
        </dl>
      )}
    </ResourceView>
  );
}
