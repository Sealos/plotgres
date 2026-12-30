import { useState } from "react";

import { describeError } from "../api/failures";
import type { Question } from "../api/types";
import { useResource } from "../api/useResource";
import { personalFolder } from "../app/folders";
import { TimeAgo } from "../app/TimeAgo";
import { describeDefinition } from "../builder/words";
import { SqlText } from "../editor/SqlText";
import { Button, Dialog } from "../ui";
import { type Draft, toDraft } from "./draft";

interface ConflictDialogProps<D extends Draft> {
  questionId: string | undefined;
  /** What could not be saved. The dialog is open while there is something. */
  mine: D | undefined;
  onClose: () => void;
  onLoad: (newest: Question) => void;
  onOverwrite: (mine: D) => Promise<void>;
  /** With the folder in which the question is now. */
  onSaveCopy: (mine: D, folderId: string) => Promise<void>;
}

/** Someone else saved a newer version: the person decides which one stays. */
export function ConflictDialog<D extends Draft>({ mine, onClose, ...props }: ConflictDialogProps<D>) {
  return (
    <Dialog
      open={mine !== undefined}
      wide
      role="alertdialog"
      title="Someone else saved a newer version"
      onClose={onClose}
    >
      {mine !== undefined && <Choices {...props} mine={mine} onClose={onClose} />}
    </Dialog>
  );
}

/** What a question asks, as text, and what that is called. */
function contentOf(draft: Draft): { name: string; text: string } {
  return draft.kind === "sql"
    ? { name: "SQL of the newer version", text: draft.sql }
    : {
        name: "What the newer version asks",
        text: draft.definition === undefined ? "" : describeDefinition(draft.definition),
      };
}

function Choices<D extends Draft>({
  questionId,
  mine,
  onClose,
  onLoad,
  onOverwrite,
  onSaveCopy,
}: ConflictDialogProps<D> & { mine: D }) {
  const newest = useResource<Question>(questionId === undefined ? undefined : `/api/questions/${questionId}`);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const { data } = newest;
  const theirs = data && contentOf(toDraft(data));

  const attempt = (work: Promise<void>) => {
    setPending(true);
    work
      .catch((failure: unknown) => {
        setError(describeError(failure));
        // There can be yet another version by now.
        newest.reload();
      })
      .finally(() => {
        setPending(false);
      });
  };

  return (
    <>
      <p>
        {data === undefined ? (
          (newest.error?.message ?? "Looking at the newer version.")
        ) : (
          <>
            <strong>{data.name}</strong> was changed <TimeAgo time={data.updated_at} />, after you opened it. Your
            changes are still in the editor.
          </>
        )}
      </p>
      {theirs !== undefined && theirs.text !== contentOf(mine).text && (
        <details>
          <summary>{theirs.name}</summary>
          <pre style={{ maxHeight: "14rem", overflow: "auto" }}>
            {mine.kind === "sql" ? <SqlText text={theirs.text} /> : theirs.text}
          </pre>
        </details>
      )}
      <div role="alert">{error !== undefined && <p>{`Not saved. ${error}`}</p>}</div>
      <div style={{ display: "flex", flexWrap: "wrap", gap: "var(--space-2)" }}>
        <Button
          variant="primary"
          pending={pending}
          onClick={() => {
            attempt(onSaveCopy(mine, data?.folder_id ?? personalFolder));
          }}
          data-autofocus
        >
          Save mine as a new question
        </Button>
        <Button
          pending={pending || data === undefined}
          onClick={() => {
            if (data !== undefined) {
              attempt(onOverwrite({ ...mine, version: data.version }));
            }
          }}
        >
          Replace theirs with mine
        </Button>
        <Button
          pending={pending || data === undefined}
          onClick={() => {
            if (data !== undefined) {
              onLoad(data);
            }
          }}
        >
          Discard mine and load theirs
        </Button>
        <Button variant="quiet" onClick={onClose}>
          Keep editing
        </Button>
      </div>
    </>
  );
}
