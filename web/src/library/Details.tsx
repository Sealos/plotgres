import { Link } from "react-router";

import type { Dashboard, Named, Question } from "../api/types";
import { useResource } from "../api/useResource";
import { nameOfFolder } from "../app/folders";
import { useFolders } from "../app/library";
import type { Chosen } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import styles from "./Details.module.css";

/** Whose something is, who changed it last, and where it is used. */
export function Details({ item: { kind, id }, onClose }: { item: Chosen; onClose: () => void }) {
  const whole = useResource<Question | Dashboard>(`/api/${kind}s/${id}`);
  const usage = useResource<{ dashboards: readonly Named[] }>(kind === "question" ? `/api/questions/${id}/usage` : undefined);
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
            </>
          )}
        </dl>
      )}
    </ResourceView>
  );
}
