import { useEffect, useRef, useState } from "react";

import { ApiError, isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { useSession } from "../session/session";
import { Button, Dialog, ErrorState, LoadingState, TextArea } from "../ui";
import { ChangedLines } from "../versions/ChangedLines";
import { hasAgreed, noteAgreement } from "./agreed";
import styles from "./SqlHelp.module.css";
import type { Proposal, Sending, WantedHelp } from "./types";

const titles: Record<WantedHelp["kind"], string> = {
  describe: "Describe what you want",
  explain: "Explain this SQL",
  correct: "Help with this error",
};

/** The lines of an answer. The last one has an answer or an error. */
interface Line {
  state?: string;
  answer?: Proposal;
  sent?: Sending;
  error?: { code: string; message: string; request_id?: string };
}

interface SqlHelpProps {
  connectionId: string;
  wanted: WantedHelp;
  /** Puts SQL in place of all that is in the editor. Nothing runs. */
  onTake: (sql: string) => void;
  onClose: () => void;
}

/** Asks a language model for help with SQL. What it answers is a text to read, and SQL to take or to discard. */
export function SqlHelp({ connectionId, wanted, onTake, onClose }: SqlHelpProps) {
  const { api, user } = useSession();
  const path = `/api/connections/${connectionId}/sql-help`;
  const [question, setQuestion] = useState("");
  /** What would be sent, and for which question. */
  const [preview, setPreview] = useState<{ sending: Sending; question: string }>();
  const [showsSent, setShowsSent] = useState(false);
  const [failure, setFailure] = useState<string>();
  const [waiting, setWaiting] = useState(false);
  const [answer, setAnswer] = useState<{ proposal: Proposal; sent: Sending | undefined }>();
  const request = useRef<AbortController>(undefined);
  const body = (asked: string) => ({
    kind: wanted.kind,
    question: asked,
    sql: wanted.sql,
    ...(wanted.error === undefined ? {} : { error: wanted.error }),
  });

  /** Asks what would be sent. Nothing leaves Plotgres for that. */
  async function look(asked: string, show: (sending: Sending) => boolean) {
    const controller = new AbortController();
    request.current?.abort();
    request.current = controller;
    try {
      const sending = await api.request<Sending>(`${path}/preview`, {
        method: "POST",
        body: body(asked),
        signal: controller.signal,
      });
      setPreview({ sending, question: asked });
      setFailure(undefined);
      setShowsSent(show(sending));
    } catch (error) {
      if (!isAborted(error, controller.signal)) {
        setFailure(describeError(error));
      }
    }
  }
  const mustRead = (sending: Sending) => !hasAgreed(user.id, connectionId, sending.receiver);
  const first = useRef(look);
  useEffect(() => {
    // With a question, there is more to read once it is written.
    void first.current("", (sending) => wanted.kind !== "describe" && mustRead(sending));
    return () => {
      request.current?.abort();
    };
    // oxlint-disable-next-line react/exhaustive-deps -- Only once: each opening has a component of its own.
  }, []);

  const asked = question.trim();
  const isCurrent = preview?.question === asked;
  const reads = showsSent && isCurrent;
  const mayAsk = preview !== undefined && (wanted.kind !== "describe" || asked !== "");

  async function send({ receiver }: Sending) {
    const controller = new AbortController();
    request.current?.abort();
    request.current = controller;
    noteAgreement(user.id, connectionId, receiver);
    setFailure(undefined);
    setWaiting(true);
    try {
      let last: Line = {};
      for await (const lines of api.stream<Line>(path, {
        method: "POST",
        body: { ...body(asked), receiver },
        signal: controller.signal,
      })) {
        last = lines.at(-1) ?? last;
      }
      if (last.error !== undefined) {
        throw new ApiError(last.error.code, last.error.message);
      }
      if (last.answer === undefined) {
        throw new ApiError("connection_lost", "The connection to Plotgres was lost.");
      }
      setAnswer({ proposal: last.answer, sent: last.sent });
      setShowsSent(false);
    } catch (error) {
      if (!isAborted(error, controller.signal)) {
        if (error instanceof ApiError && error.code === "receiver_changed") {
          await look(asked, () => true);
        }
        setFailure(describeError(error));
      }
    }
    setWaiting(false);
  }

  function press() {
    if (preview === undefined || !mayAsk) {
      return;
    }
    if (mustRead(preview.sending) && !reads) {
      void look(asked, () => true);
    } else {
      void send(preview.sending);
    }
  }

  const proposal = answer?.proposal;
  const isSame = proposal?.sql.trim() === wanted.sql.trim();
  const canTake = proposal !== undefined && proposal.sql !== "" && !isSame;
  return (
    <Dialog
      open
      wide
      title={titles[wanted.kind]}
      onClose={onClose}
      {...(proposal === undefined ? {} : { loses: canTake ? "The proposal will be lost." : (false as const) })}
      actions={
        proposal !== undefined ? (
          canTake ? (
            <>
              <Button onClick={onClose}>Discard</Button>
              <Button
                variant="primary"
                onClick={() => {
                  onTake(proposal.sql);
                }}
              >
                Use this SQL
              </Button>
            </>
          ) : (
            <Button variant="primary" onClick={onClose}>
              Close
            </Button>
          )
        ) : waiting ? (
          <Button
            icon="stop"
            onClick={() => {
              request.current?.abort();
            }}
          >
            Stop
          </Button>
        ) : (
          <>
            {preview !== undefined && !mustRead(preview.sending) && !reads && (
              <Button
                onClick={() => {
                  void look(asked, () => true);
                }}
              >
                Show what is sent
              </Button>
            )}
            <Button variant="primary" aria-disabled={!mayAsk} onClick={press}>
              {preview !== undefined && mustRead(preview.sending) && !reads ? "Read what is sent" : "Send"}
            </Button>
          </>
        )
      }
    >
      <div className={styles.content}>
        {proposal === undefined ? (
          <>
            {wanted.kind === "describe" && (
              <TextArea
                name="question"
                label="What do you want to know?"
                rows={3}
                maxLength={2000}
                value={question}
                readOnly={waiting}
                data-autofocus
                onChange={({ target }) => {
                  setQuestion(target.value);
                }}
                hint="Such as: the sales of each month in this year, without returns."
              />
            )}
            {preview !== undefined && <Destination sending={preview.sending} wanted={wanted} />}
            {reads && !waiting && <Sent sending={preview.sending} />}
            {waiting && <LoadingState visible>Waiting for the model. Nothing runs until it answers.</LoadingState>}
            {preview === undefined && failure === undefined && <LoadingState>Reading the schema</LoadingState>}
          </>
        ) : (
          <>
            {proposal.sql !== "" &&
              (isSame ? (
                <p>The proposal is the same as your SQL.</p>
              ) : (
                <ChangedLines
                  name={wanted.sql.trim() === "" ? "Proposed SQL" : "Difference to your SQL"}
                  before={wanted.sql.trim()}
                  after={proposal.sql}
                />
              ))}
            {proposal.text !== "" && <p className={styles.answer}>{proposal.text}</p>}
            <p className={styles.note}>
              The answer can be wrong, even if it looks right.{" "}
              {canTake
                ? "Read the SQL before you run it: nothing runs until you do."
                : "Compare it with what you know about the data."}
            </p>
            {answer?.sent !== undefined &&
              (showsSent ? (
                <Sent sending={answer.sent} />
              ) : (
                <div>
                  <Button
                    variant="quiet"
                    onClick={() => {
                      setShowsSent(true);
                    }}
                  >
                    Show what was sent
                  </Button>
                </div>
              ))}
          </>
        )}
        {failure !== undefined && (
          <ErrorState
            title="No help this time"
            action={
              preview === undefined && (
                <Button
                  onClick={() => {
                    setFailure(undefined);
                    void look(asked, () => false);
                  }}
                >
                  Try again
                </Button>
              )
            }
          >
            {failure}
          </ErrorState>
        )}
      </div>
    </Dialog>
  );
}

/** To whom it goes and what, in one or two sentences. */
function Destination({
  sending: { receiver, tables_sent: sent, tables_total: total, incomplete = false },
  wanted: { kind, sql },
}: {
  sending: Sending;
  wanted: WantedHelp;
}) {
  const parts = [
    ...(kind === "describe" ? ["what you write here"] : []),
    ...(sql.trim() === "" ? [] : ["the SQL in the editor"]),
    ...(kind === "correct" ? ["the kind and the place of the error"] : []),
  ];
  const count =
    sent === total
      ? `all ${total === 1 ? "tables, which is one" : `${String(total)} tables`}`
      : `${String(sent)} of ${String(total)} tables`;
  return (
    <div className={styles.note}>
      <p>
        This goes to the model <strong>{receiver.model}</strong> at <strong>{receiver.host}</strong>: {parts.join(", ")}
        , and the names, types, keys and comments of {count}. Rows, results and the values of parameters stay here.
      </p>
      {sent < total && (
        <p>
          Not everything fits. Tables that your text or SQL names come first, then those with a key to them, then those
          with a similar name.
        </p>
      )}
      {incomplete && <p>The database has more tables than Plotgres reads.</p>}
    </div>
  );
}

/** Exactly what is sent. */
function Sent({
  sending: { instructions, message, left_out: leftOut, tables_sent: sent, tables_total: total },
}: {
  sending: Sending;
}) {
  const more = total - sent - leftOut.length;
  return (
    <>
      <pre className={styles.sent} tabIndex={0} role="region" aria-label="What is sent">
        {message}
      </pre>
      <details>
        <summary>With these rules for the model, which are always the same</summary>
        <pre className={styles.sent} tabIndex={0} role="region" aria-label="Rules for the model">
          {instructions}
        </pre>
      </details>
      {leftOut.length > 0 && (
        <details>
          <summary>
            {total - sent === 1 ? "1 table is left out" : `${String(total - sent)} tables are left out`}
          </summary>
          <p className={styles.names}>
            {leftOut.join(", ")}
            {more > 0 && ` and ${String(more)} more`}
          </p>
        </details>
      )}
    </>
  );
}
