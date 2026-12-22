import { useEffect, useState } from "react";

import { fetchReadiness, type Readiness } from "../readiness";

const messages: Record<Readiness | "checking", { title: string; detail: string }> = {
  checking: { title: "Checking", detail: "Asking the server for its status." },
  ready: { title: "Ready", detail: "The server is running and its metadata database answers." },
  starting: { title: "Starting", detail: "The server is preparing its metadata database." },
  "database-unavailable": {
    title: "Not ready",
    detail: "The server is running but cannot reach its metadata database.",
  },
  "server-unreachable": { title: "Unreachable", detail: "The server does not answer." },
};

export function StatusPage() {
  const [status, setStatus] = useState<Readiness | "checking">("checking");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    fetchReadiness(controller.signal).then(setStatus, (error: unknown) => {
      if (!controller.signal.aborted) {
        console.error(error);
        setStatus("server-unreachable");
      }
    });
    return () => {
      controller.abort();
    };
  }, [attempt]);

  const { title, detail } = messages[status];
  return (
    <section className="panel">
      <h1>Server status</h1>
      <div role="status">
        <p className="status-title" data-status={status}>
          {title}
        </p>
        <p>{detail}</p>
      </div>
      <button
        type="button"
        disabled={status === "checking"}
        onClick={() => {
          setStatus("checking");
          setAttempt(attempt + 1);
        }}
      >
        Check again
      </button>
    </section>
  );
}
