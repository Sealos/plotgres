import { Link } from "react-router";

import type { ConnectionDetails } from "../api/types";
import { timeAgo } from "../app/time";
import { Button } from "../ui";
import { Note } from "./Note";
import styles from "./Note.module.css";
import { excessWords, worstExcess } from "./rights";
import { useHideRights } from "./useHideRights";

/** Warns that the user of a connection can do more than read, until that ends or somebody hides it. */
export function RightsNote({
  connection: { id, username, rights_check: check, ...settings },
  onHidden,
}: {
  connection: ConnectionDetails;
  onHidden: () => void;
}) {
  const { pending, region, hide } = useHideRights(id, onHidden);
  const worst = worstExcess(check);
  return (
    <div ref={region} tabIndex={-1} className={styles.above}>
      {typeof check?.checked_at === "string" && worst !== undefined && (
        <Note
          tone="warning"
          title="This database user can do more than read"
          actions={
            <>
              <Link to={`/connections/${id}/user`}>Show its rights and the SQL to revoke them</Link>
              <Button
                variant="quiet"
                pending={pending}
                onClick={() => {
                  hide(check.excess.map(({ kind }) => kind));
                }}
              >
                Hide warning
              </Button>
            </>
          }
        >
          {username} {excessWords[worst].long}.{" "}
          {worst === "controls_server" && !settings.allow_server_programs
            ? "Plotgres refuses to use this connection unless you allow that in its settings."
            : "Anyone who can write SQL on this connection could do the same. Plotgres only needs read access."}{" "}
          Checked {timeAgo(check.checked_at)}.
        </Note>
      )}
    </div>
  );
}
