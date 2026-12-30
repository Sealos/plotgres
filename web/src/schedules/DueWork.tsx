import type { DueWorkState } from "../api/types";
import { guide } from "../app/guide";
import { useSession } from "../session/session";
import { describeTime } from "./words";

/** For whoever plans something, where the server does not start it by itself. */
export function DueWorkHint() {
  const {
    user: { due_work },
  } = useSession();
  return (
    due_work !== undefined && (
      <p>
        {due_work === "off"
          ? "Schedules are turned off on this Plotgres, so you cannot save this. The person who runs the server can turn them on."
          : "In this Plotgres, schedules run only when something outside starts them. So this can run later than planned, and less often."}
      </p>
    )
  );
}

/** The same for administrators, with what they need to find out whether it works. */
export function DueWorkNote({ state: { mode, called_at, waiting_since } }: { state: DueWorkState }) {
  if (mode === "off") {
    return <p>Nothing here runs, because PLOTGRES_DUE_WORK is off.</p>;
  }
  return (
    <p>
      {called_at === null
        ? "Nothing has called the address for due work yet, so nothing runs here. "
        : `This runs when something calls the address for due work. The last call was ${describeTime(called_at)}. `}
      {waiting_since !== null && <strong>{`Something has been due since ${describeTime(waiting_since)}. `}</strong>}
      <a href={guide("configuration/#due-work")} target="_blank" rel="noreferrer">
        How to call it
      </a>
    </p>
  );
}
