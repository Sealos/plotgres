import { useState } from "react";

import type { QuestionKind } from "../api/types";
import { useConnections } from "../app/connections";
import { LinkButton } from "../app/LinkButton";
import { useNamed } from "../app/pages";
import { recentKey } from "../app/recent";
import { UnsavedWork } from "../app/UnsavedWork";
import { describeDefinition } from "../builder/words";
import { canEdit, newQuestionPath } from "../connections/access";
import { dashboardOfDraft } from "../dashboards/draft";
import { SqlText } from "../editor/SqlText";
import { draftNames, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { type Draft, isEmptyDraft, isNewDraft, newKindOf, parseDraft } from "./draft";

const words: Record<QuestionKind, { title: string; text: string; mayNot: string }> = {
  sql: {
    title: "Your unsaved SQL",
    text: "SQL",
    mayNot: "You cannot write SQL on any connection now, so copy what you want to keep.",
  },
  builder: {
    title: "Your unsaved question",
    text: "What it asks",
    mayNot: "You cannot build questions on any connection now.",
  },
};

const textOf = (draft: Draft) =>
  draft.kind === "sql" ? draft.sql : draft.definition === undefined ? "" : describeDefinition(draft.definition);

/**
 * Offers the unsaved work of a question that cannot be opened for changing any more, because
 * it was deleted or because of what this person may do now. Shows nothing if there is none.
 */
export function UnsavedQuestion({ name }: { name: string }) {
  const { user } = useSession();
  const { data } = useConnections();
  const [draft, setDraft] = useState<Draft | undefined>(() => parseDraft(readDraft(user.id, name)));
  if (draft === undefined || isEmptyDraft(draft) || data === undefined) {
    return null;
  }
  const { kind } = draft;
  const { title, text, mayNot } = words[kind];
  const canContinue = data.connections.some(({ access }) => canEdit(kind, access));
  return (
    <UnsavedWork
      title={draft.name === "" ? title : `${title} of ${draft.name}`}
      explanation={
        <>
          {!isNewDraft(name) &&
            "This question was deleted, or you cannot change it any more. If it is in the archive, restore it to continue. "}
          {canContinue ? "You can save what you made as a new question." : mayNot}
        </>
      }
      text={draft.kind === "sql" ? <SqlText text={draft.sql} /> : textOf(draft)}
      textLabel={text}
      action={
        canContinue && (
          <LinkButton to={`${newQuestionPath(kind)}?draft=${encodeURIComponent(name)}`}>
            Continue as a new question
          </LinkButton>
        )
      }
      onDiscard={() => {
        writeDraft(user.id, name, undefined);
        setDraft(undefined);
      }}
    />
  );
}

/** The unsaved work that no entry in the list of questions leads to. */
export function UnlistedQuestions() {
  const { user } = useSession();
  const { data } = useConnections();
  const names = draftNames(user.id).filter((name) => dashboardOfDraft(name) === undefined);
  const find = useNamed(
    names.filter((name) => newKindOf(name) === undefined).map((name) => recentKey("questions", name)),
  );
  const isReachable = (name: string) => {
    const kind = newKindOf(name);
    // People who may make such a question reach their new one with the button that creates it.
    return kind === undefined
      ? find(recentKey("questions", name)) !== null
      : data?.connections.some(({ access }) => canEdit(kind, access)) === true;
  };
  return names.filter((name) => !isReachable(name)).map((name) => <UnsavedQuestion key={name} name={name} />);
}
