import { useState } from "react";
import { useParams, useSearchParams } from "react-router";

import type { ConnectionSummary, Question } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { QuestionView } from "./QuestionView";
import { SqlQuestion } from "./SqlQuestion";

const back = { to: "/questions", label: "Go to the questions" };

const usable = (connections: readonly ConnectionSummary[]) => connections.filter(({ access }) => access === "sql");

/**
 * /questions/new and /questions/:id. Saving a new question changes the address, but
 * not the screen: its editor and its result stay.
 */
export function QuestionPage() {
  const { id = "" } = useParams();
  const [created, setCreated] = useState<Question>();
  const [shown, setShown] = useState({ id, screen: 0 });
  if (shown.id !== id) {
    const same = created?.id === id;
    setShown({ id, screen: same ? shown.screen : shown.screen + 1 });
    if (!same) {
      setCreated(undefined);
    }
  }
  const isNew = id === "new" || created?.id === id;
  const question = useResource<Question>(isNew ? undefined : `/api/questions/${encodeURIComponent(id)}`);

  return isNew ? (
    <NewQuestion key={shown.screen} onCreated={setCreated} />
  ) : (
    <ResourceView resource={question} loading="Loading the question" failed="The question could not be loaded" back={back}>
      {(data) => <SavedQuestion key={shown.screen} question={data} onCreated={setCreated} />}
    </ResourceView>
  );
}

function NewQuestion({ onCreated }: { onCreated: (question: Question) => void }) {
  const { user } = useSession();
  const connections = useConnections();
  const [search] = useSearchParams();
  usePageTitle("New question");
  return (
    <ResourceView resource={connections} loading="Loading the connections" failed="The connections could not be loaded">
      {({ connections: items }) =>
        usable(items).length === 0 ? (
          <>
            <h1 className="visually-hidden">New question</h1>
            <EmptyState
              title="There is no database you can query"
              action={
                user.role === "administrator" ? (
                  <LinkButton to="/connections/new" variant="primary">Connect a database</LinkButton>
                ) : (
                  <LinkButton to="/questions">Go to the questions</LinkButton>
                )
              }
            >
              {user.role === "administrator"
                ? "Connect a PostgreSQL database first."
                : "Writing SQL needs the access level SQL on a connection. An administrator can give it to you."}
            </EmptyState>
          </>
        ) : (
          <SqlQuestion connections={usable(items)} connectionId={search.get("connection") ?? undefined} onCreated={onCreated} />
        )
      }
    </ResourceView>
  );
}

function SavedQuestion({ question, onCreated }: { question: Question; onCreated: (question: Question) => void }) {
  const connections = useConnections();
  if (question.access !== "sql" || question.sql === undefined) {
    return <QuestionView question={question} />;
  }
  return (
    <ResourceView resource={connections} loading="Loading the connections" failed="The connections could not be loaded">
      {({ connections: items }) => <SqlQuestion connections={usable(items)} question={question} onCreated={onCreated} />}
    </ResourceView>
  );
}
