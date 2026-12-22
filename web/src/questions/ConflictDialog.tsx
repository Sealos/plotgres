import { useState } from "react";

import { describeError } from "../api/failures";
import type { Question } from "../api/types";
import { useResource } from "../api/useResource";
import { TimeAgo } from "../app/TimeAgo";
import { Button, Dialog } from "../ui";
import type { Draft } from "./draft";

interface ConflictDialogProps {
  questionId: string | undefined;
  /** What could not be saved. The dialog is open while there is something. */
  mine: Draft | undefined;
  onClose: () => void;
  onLoad: (newest: Question) => void;
  onOverwrite: (mine: Draft) => Promise<void>;
  onSaveCopy: (mine: Draft) => Promise<void>;
}

/** Someone else saved a newer version: the person decides which one stays. */
export function ConflictDialog({ mine, onClose, ...props }: ConflictDialogProps) {
  return (
    <Dialog open={mine !== undefined} wide role="alertdialog" title="Someone else saved a newer version" onClose={onClose}>
      {mine !== undefined && <Choices {...props} mine={mine} onClose={onClose} />}
    </Dialog>
  );
}

function Choices({ questionId, mine, onClose, onLoad, onOverwrite, onSaveCopy }: ConflictDialogProps & { mine: Draft }) {
  const newest = useResource<Question>(questionId === undefined ? undefined : `/api/questions/${questionId}`);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const { data } = newest;

  const attempt = (work: Promise<void>) => {
    setPending(true);
    work
      .catch((failure: unknown) => {
        setError(describeError(failure));
        // There can be yet another version by now.
        newest.reload();
      })
      .finally(() => { setPending(false); });
  };

  return (
    <>
      <p>
        {data === undefined ? (
          (newest.error?.message ?? "Looking at the newer version.")
        ) : (
          <>
            <strong>{data.name}</strong> was changed <TimeAgo time={data.updated_at} />, after you opened it. Your changes
            are still in the editor.
          </>
        )}
      </p>
      {data?.sql !== undefined && data.sql !== mine.sql && (
        <details>
          <summary>SQL of the newer version</summary>
          <pre style={{ maxHeight: "14rem", overflow: "auto" }}>{data.sql}</pre>
        </details>
      )}
      <div role="alert">{error !== undefined && <p>{`Not saved. ${error}`}</p>}</div>
      <div style={{ display: "flex", flexWrap: "wrap", gap: "var(--space-2)" }}>
        <Button variant="primary" pending={pending} onClick={() => { attempt(onSaveCopy(mine)); }} data-autofocus>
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
        <Button variant="quiet" onClick={onClose}>Keep editing</Button>
      </div>
    </>
  );
}
