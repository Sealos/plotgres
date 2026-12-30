import { useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { useLatest } from "../app/late";
import owned from "../schedules/owned.module.css";
import { useSession } from "../session/session";
import { Button, Dialog } from "../ui";
import styles from "./reports.module.css";
import type { ReportInput, ReportPreview } from "./types";
import { describeOmission, describeSize } from "./words";

interface ReportTrialProps {
  dashboardId: string;
  report: ReportInput;
  /** Whether what is entered can be made. */
  isReady: boolean;
  mayTest: boolean;
}

/** Shows what recipients would get, and sends it to the person themselves. Nothing is saved. */
export function ReportTrial({ dashboardId, report, isReady, mayTest }: ReportTrialProps) {
  const { api, user } = useSession();
  const requests = useLatest();
  const [pending, setPending] = useState<"preview" | "test">();
  const [answer, setAnswer] = useState("");
  const [preview, setPreview] = useState<ReportPreview>();

  async function attempt(what: "preview" | "test") {
    const signal = requests.begin();
    setPending(what);
    setAnswer("");
    try {
      const made = await api.request<ReportPreview>(`/api/dashboards/${dashboardId}/reports/${what}`, {
        method: "POST",
        body: report,
        signal,
      });
      if (what === "preview") {
        setPreview(made);
      } else {
        setAnswer(`Sent to ${user.email}.`);
      }
    } catch (error) {
      if (isAborted(error, signal)) {
        return;
      }
      setAnswer(
        what === "preview"
          ? `There is no preview. ${describeError(error)}`
          : `The test was not sent. ${describeError(error)}`,
      );
    }
    setPending(undefined);
  }

  return (
    <div className={owned.try}>
      <Button
        icon="eye"
        pending={pending === "preview"}
        disabled={!isReady || pending === "test"}
        onClick={() => {
          void attempt("preview");
        }}
      >
        Preview
      </Button>
      {mayTest && (
        <Button
          icon="mail"
          pending={pending === "test"}
          disabled={!isReady || pending === "preview"}
          onClick={() => {
            void attempt("test");
          }}
        >
          Send a test to me
        </Button>
      )}
      <span role="status">{pending === undefined ? answer : "Running the cards. This can take a while."}</span>
      <Dialog
        open={preview !== undefined}
        wide
        title="Preview"
        onClose={() => {
          setPreview(undefined);
        }}
      >
        {preview !== undefined && <Preview preview={preview} />}
      </Dialog>
    </div>
  );
}

function Preview({ preview: { title, html, files, omitted } }: { preview: ReportPreview }) {
  return (
    <div className={styles.preview}>
      <p>
        Subject: <strong>{title}</strong>. This is the email. Slack and Teams get the figures, the first rows of tables,
        and a link. A webhook gets the same as data. No files or pictures go there.
      </p>
      {omitted.length > 0 && (
        <div role="group" aria-label="Missing cards">
          <p>These cards are missing. Recipients see a shorter reason.</p>
          <ul>
            {omitted.map((omission, index) => (
              <li key={index}>{describeOmission(omission)}</li>
            ))}
          </ul>
        </div>
      )}
      {/* The server escaped every value. Without any permission, nothing in it could run either. */}
      <iframe className={styles.email} title="Email" sandbox="" srcDoc={html} />
      {files.length > 0 && (
        <p>{`Files: ${files.map(({ name, bytes }) => `${name} (${describeSize(bytes)})`).join(", ")}`}</p>
      )}
    </div>
  );
}
