import { Link } from "react-router";

import type { Dashboard, DashboardUsage, Named, Question, QuestionUsage } from "../api/types";
import { useResource } from "../api/useResource";
import { nameOfFolder } from "../app/folders";
import { LastChange } from "../app/LastChange";
import { useFolders } from "../app/library";
import type { Chosen } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import styles from "./Details.module.css";

/** Alerts or reports that the person may see. */
function Scheduled({
  kind,
  items,
  onClose,
}: {
  kind: "alert" | "report";
  items: readonly Named[];
  onClose: () => void;
}) {
  return (
    <>
      <dt>{kind === "alert" ? "Alerts" : "Reports"}</dt>
      <dd>
        {items.length === 0 ? (
          "None that you can see"
        ) : (
          <ul>
            {items.map(({ id, name }) => (
              <li key={id}>
                <Link to={`/${kind}s`} onClick={onClose}>
                  {name}
                </Link>
              </li>
            ))}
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
          {item.description !== "" && (
            <>
              <dt>Description</dt>
              <dd>{item.description}</dd>
            </>
          )}
          <dt>Owner</dt>
          <dd>{item.owner.name}</dd>
          <dt>Author</dt>
          <dd>{item.created_by.name}</dd>
          <dt>Last change</dt>
          <dd>
            <LastChange item={item} />
          </dd>
          <dt>Folder</dt>
          <dd>{nameOfFolder(folders, item.folder_id)}</dd>
          {item.tags.length > 0 && (
            <>
              <dt>Tags</dt>
              <dd>{item.tags.join(", ")}</dd>
            </>
          )}
          {"connection" in item && (
            <>
              <dt>Connection</dt>
              <dd>{item.connection.name}</dd>
            </>
          )}
          {kind === "question" && (
            <>
              <dt>Used on</dt>
              <dd>
                {usage.data === undefined ? (
                  (usage.error?.message ?? "Looking")
                ) : usage.data.dashboards.length === 0 ? (
                  "No dashboard that you can see"
                ) : (
                  <ul>
                    {usage.data.dashboards.map((dashboard) => (
                      <li key={dashboard.id}>
                        <Link to={`/dashboards/${dashboard.id}`} onClick={onClose}>
                          {dashboard.name}
                        </Link>
                      </li>
                    ))}
                  </ul>
                )}
              </dd>
              {usage.data !== undefined && usage.data.filters.length > 0 && (
                <>
                  <dt>List of filters</dt>
                  <dd>
                    <ul>
                      {usage.data.filters.map(({ dashboard, name }, index) => (
                        <li key={index}>
                          {name} on{" "}
                          <Link to={`/dashboards/${dashboard.id}`} onClick={onClose}>
                            {dashboard.name}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </dd>
                </>
              )}
              {usage.data !== undefined && usage.data.questions.length > 0 && (
                <>
                  <dt>Read by</dt>
                  <dd>
                    <ul>
                      {usage.data.questions.map((reader) => (
                        <li key={reader.id}>
                          <Link to={`/questions/${reader.id}`} onClick={onClose}>
                            {reader.name}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </dd>
                </>
              )}
              {usage.data !== undefined && <Clicks items={usage.data.clicks} onClose={onClose} />}
              {usage.data !== undefined && <Scheduled kind="alert" items={usage.data.alerts} onClose={onClose} />}
            </>
          )}
          {dashboardUsage.data !== undefined && <Clicks items={dashboardUsage.data.clicks} onClose={onClose} />}
          {dashboardUsage.data !== undefined && (
            <Scheduled kind="report" items={dashboardUsage.data.reports} onClose={onClose} />
          )}
          {dashboardUsage.data !== undefined && dashboardUsage.data.public_links > 0 && (
            <>
              <dt>Public links</dt>
              <dd>{`${String(dashboardUsage.data.public_links)}, which stop if it becomes private`}</dd>
            </>
          )}
          {dashboardUsage.data?.embedded === true && (
            <>
              <dt>Other sites</dt>
              <dd>Can show it, until it becomes private</dd>
            </>
          )}
          {dashboardUsage.error !== undefined && (
            <>
              <dt>Reports</dt>
              <dd>{dashboardUsage.error.message}</dd>
            </>
          )}
        </dl>
      )}
    </ResourceView>
  );
}

const Clicks = ({ items, onClose }: { items: readonly Named[]; onClose: () => void }) =>
  items.length === 0 ? null : (
    <>
      <dt>Opened by a click on</dt>
      <dd>
        <ul>
          {items.map(({ id, name }) => (
            <li key={id}>
              <Link to={`/dashboards/${id}`} onClick={onClose}>
                {name}
              </Link>
            </li>
          ))}
        </ul>
      </dd>
    </>
  );
