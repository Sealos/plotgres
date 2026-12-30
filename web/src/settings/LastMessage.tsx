import { useResource } from "../api/useResource";
import { TimeAgo } from "../app/TimeAgo";
import { useAutoRefresh } from "../dashboards/useAutoRefresh";
import { type DeliveryPage, secondsToNextLook } from "./deliveries";

/** Whether the newest message to a user was sent. It says nothing if there is none. */
export function LastMessage({ userId }: { userId: string }) {
  const { data, loading, reload } = useResource<DeliveryPage | undefined>(`/api/deliveries?user_id=${userId}`);
  const last = data?.deliveries[0];
  useAutoRefresh({ seconds: last === undefined ? null : secondsToNextLook(last), busy: loading, refresh: reload });
  if (last === undefined) {
    return null;
  }
  const { status, recipient, finished_at: finished, error } = last;
  return (
    <p role="status">
      {status === "waiting" &&
        (error === null
          ? `An email to ${recipient} is waiting to be sent.`
          : `An email to ${recipient} was not sent yet, and Plotgres tries again. ${error}`)}
      {status === "sent" && (
        <>
          The last email to {recipient} was sent <TimeAgo time={finished ?? last.created_at} />.
        </>
      )}
      {status === "failed" && `The last email to ${recipient} was not sent. ${error ?? ""}`}
      {status === "cancelled" &&
        `The last email to ${recipient} was cancelled, because something changed before it was sent.`}
    </p>
  );
}
