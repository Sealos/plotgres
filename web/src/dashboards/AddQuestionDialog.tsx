import { useState } from "react";

import { describeError } from "../api/failures";
import type { QuestionSummary } from "../api/types";
import { visualizationNames } from "../app/library";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { Badge, Dialog, EmptyState } from "../ui";
import styles from "./AddQuestionDialog.module.css";

interface AddQuestionDialogProps {
  open: boolean;
  onClose: () => void;
  onAdd: (question: QuestionSummary) => Promise<void>;
}

/** Chooses one of the saved questions that this person may see. */
export function AddQuestionDialog({ open, onClose, onAdd }: AddQuestionDialogProps) {
  return (
    <Dialog open={open} title="Add a question" onClose={onClose}>
      <Questions onAdd={onAdd} />
    </Dialog>
  );
}

function Questions({ onAdd }: Pick<AddQuestionDialogProps, "onAdd">) {
  const questions = useResource<{ questions: readonly QuestionSummary[] }>("/api/questions");
  const [search, setSearch] = useState("");
  const [pending, setPending] = useState<string>();
  const [error, setError] = useState<string>();

  return (
    <ResourceView resource={questions} loading="Loading the questions" failed="The questions could not be loaded">
      {({ questions: items }) => {
        if (items.length === 0) {
          return <EmptyState title="No questions yet">Save a question first. It can then be added here.</EmptyState>;
        }
        const found = items.filter(({ name, description, connection }) => matches(search, name, description, connection.name));
        return (
          <div className={styles.picker}>
            <SearchField label="Search questions" value={search} onChange={setSearch} autoFocus />
            <div role="alert" className={styles.problem}>{error !== undefined && <p>{`The question was not added. ${error}`}</p>}</div>
            {found.length === 0 && <p>No question has these words in its name or description.</p>}
            <ul className={styles.list} aria-label="Questions">
              {found.map((question) => (
                <li key={question.id}>
                  <button
                    type="button"
                    aria-disabled={pending !== undefined}
                    onClick={() => {
                      if (pending === undefined) {
                        setPending(question.id);
                        onAdd(question).catch((failure: unknown) => {
                          setError(describeError(failure));
                          setPending(undefined);
                        });
                      }
                    }}
                  >
                    <span className={styles.name}>{question.name}</span>
                    <Badge>{visualizationNames[question.visualization_type]}</Badge>
                    <span className={styles.connection}>{question.connection.name}</span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        );
      }}
    </ResourceView>
  );
}
