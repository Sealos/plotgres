import { Link } from "react-router";

import type { ConnectionDetails } from "../api/types";
import { timeAgo } from "../app/time";
import { Button } from "../ui";
import { Note } from "./Note";
import { excessWords, worstExcess } from "./rights";
import { useHideRights } from "./useHideRights";

/** Warns that the user of a connection can do more than read, until that ends or somebody hides it. */
export function RightsNote({ connection: { id, username, rights_check: check, ...settings }, onHidden }: { connection: ConnectionDetails; onHidden: () => void }) {
  const { pending, region, hide } = useHideRights(id, onHidden);
  const worst = worstExcess(check);
  return (
    <div ref={region} tabIndex={-1}>
      {typeof check?.checked_at === "string" && worst !== undefined && (
        <Note
          tone="warning"
          title="The database user can do more than read"
          actions={
            <>
              <Link to={`/connections/${id}/user`}>See its rights, with the SQL that takes them away</Link>
              <Button variant="quiet" pending={pending} onClick={() => { hide(check.excess.map(({ kind }) => kind)); }}>Hide warning</Button>
            </>
          }
        >
          <strong>{username} {excessWords[worst].long}.</strong> {worst === "controls_server" && !settings.allow_server_programs
            ? "Plotgres does not use such a connection unless its settings allow it."
            : "Everyone who may write SQL here could do that too. Plotgres only needs to read."}
          {" "}Checked {timeAgo(check.checked_at)}.
        </Note>
      )}
    </div>
  );
}
