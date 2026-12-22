import { useState } from "react";

import { useConnections } from "../app/connections";
import { LinkButton } from "../app/LinkButton";
import { draftNames, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { Button } from "../ui";
import { type Draft, newDraftName, parseDraft } from "./draft";
import styles from "./UnsavedSql.module.css";

/**
 * Offers the unsaved SQL of a question that cannot be opened for writing any more, because
 * it was deleted or because of what this person may do now. Shows nothing if there is none.
 */
export function UnsavedSql({ name }: { name: string }) {
  const { user } = useSession();
  const { data } = useConnections();
  const [draft, setDraft] = useState<Draft | undefined>(() => parseDraft(readDraft(user.id, name)));
  if (draft === undefined || draft.sql.trim() === "" || data === undefined) {
    return null;
  }
  const canWrite = data.connections.some(({ access }) => access === "sql");
  const title = draft.name === "" ? "Your unsaved SQL" : `Your unsaved SQL of ${draft.name}`;
  return (
    <section className={styles.unsaved} aria-label={title}>
      <h2>{title}</h2>
      <p>
        {name !== newDraftName && "This question was deleted, or you may not change it any more. "}
        {canWrite
          ? "You can save what you wrote as a new question."
          : "You may not write SQL on any connection now, so copy what you want to keep."}
      </p>
      {/* Reachable with the keyboard, because it can be longer than its place. */}
      <pre tabIndex={0} role="group" aria-label="SQL">{draft.sql}</pre>
      <div className={styles.actions}>
        {canWrite && (
          <LinkButton to={`/questions/new?draft=${encodeURIComponent(name)}`}>Continue as a new question</LinkButton>
        )}
        <Button
          variant="quiet"
          onClick={() => {
            writeDraft(user.id, name, undefined);
            setDraft(undefined);
          }}
        >
          Discard it
        </Button>
      </div>
    </section>
  );
}

/** The unsaved SQL that no entry in the list of questions leads to. */
export function UnlistedSql({ listed }: { listed: readonly { id: string }[] }) {
  const { user } = useSession();
  const { data } = useConnections();
  // People who may write reach their new question with the button that creates one.
  const reachable = new Set(listed.map(({ id }) => id));
  if (data?.connections.some(({ access }) => access === "sql") === true) {
    reachable.add(newDraftName);
  }
  return draftNames(user.id)
    .filter((name) => !reachable.has(name))
    .map((name) => <UnsavedSql key={name} name={name} />);
}
