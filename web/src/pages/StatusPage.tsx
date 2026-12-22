import { useEffect, useState } from "react";

import { fetchReadiness, type Readiness } from "../readiness";
import { Badge, Button } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./StatusPage.module.css";

interface Message {
  title: string;
  detail: string;
  tone: "neutral" | "success" | "warning" | "danger";
}

const messages: Record<Readiness | "checking", Message> = {
  checking: { title: "Checking", detail: "Asking the server for its status.", tone: "neutral" },
  ready: { title: "Ready", detail: "The server is running and its metadata database answers.", tone: "success" },
  starting: { title: "Starting", detail: "The server is preparing its metadata database.", tone: "warning" },
  "database-unavailable": {
    title: "Not ready",
    detail: "The server is running but cannot reach its metadata database.",
    tone: "danger",
  },
  "server-unreachable": { title: "Unreachable", detail: "The server does not answer.", tone: "danger" },
};

export function StatusPage() {
  usePageTitle("Server status");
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

  const { title, detail, tone } = messages[status];
  return (
    <>
      <h1>Server status</h1>
      <div role="status" className={styles.status}>
        <Badge tone={tone}>{title}</Badge>
        <p>{detail}</p>
      </div>
      <Button
        pending={status === "checking"}
        onClick={() => {
          setStatus("checking");
          setAttempt(attempt + 1);
        }}
      >
        Check again
      </Button>
    </>
  );
}
