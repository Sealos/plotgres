import { useState } from "react";

import { describeError } from "../api/failures";
import type { QuestionSummary } from "../api/types";
import { nameOfFolder, personalFolder } from "../app/folders";
import { useFolders, useQuestions, visualizationNames } from "../app/library";
import { useMove } from "../app/moving";
import { ResourceView } from "../app/ResourceView";
import { SearchField } from "../app/SearchField";
import { useFreshQuestions, useSearched } from "../app/pages";
import { Badge, Button, Dialog, EmptyState } from "../ui";
import styles from "./AddQuestionDialog.module.css";

interface AddQuestionDialogProps {
  open: boolean;
  onClose: () => void;
  onAdd: (questions: readonly QuestionSummary[]) => Promise<void>;
  /** The folder of the dashboard. If others see it, a private question has to be shared first. */
  folderId: string;
}

/** Chooses one or several of the saved questions that this person may see. */
export function AddQuestionDialog({ open, onClose, onAdd, folderId }: AddQuestionDialogProps) {
  return (
    <Dialog open={open} title="Add questions" onClose={onClose}>
      <Questions onAdd={onAdd} onClose={onClose} folderId={folderId} />
    </Dialog>
  );
}

function Questions({ onAdd, onClose, folderId }: Omit<AddQuestionDialogProps, "open">) {
  const { folders } = useFolders();
  const move = useMove();
  /** In the order in which they were chosen, which is that of the new cards. */
  const [chosen, setChosen] = useState<readonly QuestionSummary[]>([]);
  /** Whether some are private, about which the person has to decide. */
  const [isAsking, setIsAsking] = useState(false);
  const questions = useQuestions();
  useFreshQuestions();
  const [search, setSearch] = useState("");
  const { items: found = [], onMore, loading, error: missing } = useSearched("questions", search);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  const add = (before: Promise<void> = Promise.resolve()) => {
    setPending(true);
    setError(undefined);
    before
      .then(() => onAdd(chosen))
      .catch((failure: unknown) => {
        setError(describeError(failure));
        setPending(false);
      });
  };
  const hidden = folderId === personalFolder ? [] : chosen.filter((question) => question.folder_id === personalFolder);
  const notAdded = (
    <div role="alert" className={styles.problem}>
      {error !== undefined && (
        <p>{`${chosen.length === 1 ? "The question was" : "The questions were"} not added. ${error}`}</p>
      )}
    </div>
  );

  if (isAsking) {
    const place = nameOfFolder(folders, folderId);
    return (
      <div className={styles.picker}>
        <p>
          <strong>{hidden.map(({ name }) => name).join(", ")}</strong>
          {` ${hidden.length === 1 ? "is" : "are"} in your personal folder, and others can see this dashboard. Move ${hidden.length === 1 ? "the question" : "these questions"} to ${place}, so that they can see ${hidden.length === 1 ? "it" : "them"} too?`}
        </p>
        {notAdded}
        <div>
          <Button
            variant="primary"
            data-autofocus
            pending={pending}
            onClick={() => {
              add(
                move(
                  hidden.map(({ id }) => ({ kind: "question", id })),
                  folderId,
                ),
              );
            }}
          >
            {hidden.length === 1 ? "Share and add it" : "Share and add them"}
          </Button>{" "}
          <Button
            variant="quiet"
            onClick={() => {
              setIsAsking(false);
              setError(undefined);
            }}
          >
            Back
          </Button>
        </div>
      </div>
    );
  }
  return (
    <ResourceView resource={questions} loading="Loading the questions" failed="The questions could not be loaded">
      {({ questions: items }) => {
        if (items.length === 0) {
          return <EmptyState title="No questions yet">Save a question first. It can then be added here.</EmptyState>;
        }
        return (
          <div className={styles.picker}>
            <SearchField label="Search questions" value={search} onChange={setSearch} autoFocus />
            {notAdded}
            {found.length === 0 && (
              <p>
                {missing !== undefined
                  ? `The questions could not be loaded. ${missing.message}`
                  : loading
                    ? "Loading the questions"
                    : "No question matches."}
              </p>
            )}
            <ul className={styles.list} aria-label="Questions">
              {found.map((question) => (
                <li key={question.id}>
                  <label>
                    <input
                      type="checkbox"
                      name={`question-${question.id}`}
                      checked={chosen.some(({ id }) => id === question.id)}
                      disabled={pending}
                      onChange={(event) => {
                        setChosen(
                          event.target.checked ? [...chosen, question] : chosen.filter(({ id }) => id !== question.id),
                        );
                      }}
                    />
                    <span className={styles.name}>{question.name}</span>
                    {question.folder_id === personalFolder && <Badge>Private</Badge>}
                    <Badge>{visualizationNames[question.visualization_type]}</Badge>
                    <span className={styles.connection}>{question.connection.name}</span>
                  </label>
                </li>
              ))}
              {onMore !== undefined && (
                <li>
                  <Button variant="quiet" pending={loading} onClick={onMore}>
                    Load more
                  </Button>
                </li>
              )}
            </ul>
            <div>
              <Button
                variant="primary"
                pending={pending}
                disabled={chosen.length === 0}
                onClick={() => {
                  if (hidden.length > 0) {
                    setIsAsking(true);
                  } else {
                    add();
                  }
                }}
              >
                {chosen.length === 0
                  ? "Add"
                  : chosen.length === 1
                    ? "Add 1 question"
                    : `Add ${String(chosen.length)} questions`}
              </Button>{" "}
              <Button variant="quiet" onClick={onClose}>
                Cancel
              </Button>
            </div>
          </div>
        );
      }}
    </ResourceView>
  );
}
