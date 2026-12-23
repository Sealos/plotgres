import { useState } from "react";

import { describeError } from "../api/failures";
import type { QuestionSummary } from "../api/types";
import { nameOfFolder, personalFolder } from "../app/folders";
import { useFolders, visualizationNames } from "../app/library";
import { useMove } from "../app/moving";
import { useResource } from "../api/useResource";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useFound } from "../app/useFound";
import { Badge, Button, Dialog, EmptyState } from "../ui";
import styles from "./AddQuestionDialog.module.css";

interface AddQuestionDialogProps {
  open: boolean;
  onClose: () => void;
  onAdd: (question: QuestionSummary) => Promise<void>;
  /** The folder of the dashboard. If others see it, a private question has to be shared first. */
  folderId: string;
}

/** Chooses one of the saved questions that this person may see. */
export function AddQuestionDialog({ open, onClose, onAdd, folderId }: AddQuestionDialogProps) {
  return (
    <Dialog open={open} title="Add a question" onClose={onClose}>
      <Questions onAdd={onAdd} folderId={folderId} />
    </Dialog>
  );
}

function Questions({ onAdd, folderId }: Pick<AddQuestionDialogProps, "onAdd" | "folderId">) {
  const { folders } = useFolders();
  const move = useMove();
  /** A private one, about which the person has to decide. */
  const [asking, setAsking] = useState<QuestionSummary>();
  const questions = useResource<{ questions: readonly QuestionSummary[] }>("/api/questions");
  const [search, setSearch] = useState("");
  const byServer = useFound(search);
  const [pending, setPending] = useState<string>();
  const [error, setError] = useState<string>();

  const add = (question: QuestionSummary, before: Promise<void> = Promise.resolve()) => {
    setPending(question.id);
    before.then(() => onAdd(question)).catch((failure: unknown) => {
      setError(describeError(failure));
      setPending(undefined);
    });
  };

  if (asking !== undefined) {
    const place = nameOfFolder(folders, folderId);
    return (
      <div className={styles.picker}>
        <p><strong>{asking.name}</strong> is in your personal folder, and others can see this dashboard. Move the question to {place}, so that they can see it too?</p>
        <div role="alert" className={styles.problem}>{error !== undefined && <p>{`The question was not added. ${error}`}</p>}</div>
        <div>
          <Button variant="primary" data-autofocus pending={pending !== undefined} onClick={() => { add(asking, move([{ kind: "question", id: asking.id }], folderId)); }}>Share and add it</Button>{" "}
          <Button variant="quiet" onClick={() => { setAsking(undefined); setError(undefined); }}>Back</Button>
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
        const found = items.filter(({ id, name, description, connection, tags }) => matches(search, name, description, connection.name, ...tags) || byServer.has(id));
        return (
          <div className={styles.picker}>
            <SearchField label="Search questions" value={search} onChange={setSearch} autoFocus />
            <div role="alert" className={styles.problem}>{error !== undefined && <p>{`The question was not added. ${error}`}</p>}</div>
            {found.length === 0 && <p>No question has these words.</p>}
            <ul className={styles.list} aria-label="Questions">
              {found.map((question) => (
                <li key={question.id}>
                  <button
                    type="button"
                    aria-disabled={pending !== undefined}
                    onClick={() => {
                      if (pending === undefined && question.folder_id === personalFolder && folderId !== personalFolder) {
                        setAsking(question);
                      } else if (pending === undefined) {
                        add(question);
                      }
                    }}
                  >
                    <span className={styles.name}>{question.name}</span>
                    {question.folder_id === personalFolder && <Badge>Private</Badge>}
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
