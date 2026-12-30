import { lazy, Suspense, useState } from "react";
import { useParams, useSearchParams } from "react-router";

import type { ConnectionSummary, Question, QuestionKind } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { canEdit, newQuestionNames, newQuestionPath } from "../connections/access";
import { useSession } from "../session/session";
import { isLowerRole } from "../shell/navigation";
import { EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { WorkspaceSkeleton } from "../workspace/WorkspaceSkeleton";
import { newKindOf } from "./draft";
import { QuestionView } from "./QuestionView";
import { UnsavedQuestion } from "./UnsavedQuestion";
import type { QuestionEditorProps } from "./useQuestionDraft";

const SqlQuestion = lazy(async () => ({ default: (await import("./SqlQuestion")).SqlQuestion }));
const BuilderQuestion = lazy(async () => ({ default: (await import("./BuilderQuestion")).BuilderQuestion }));

const back = { to: "/questions", label: "Go to the questions" };

const usable = (connections: readonly ConnectionSummary[], kind: QuestionKind) =>
  connections.filter(({ access }) => canEdit(kind, access));

/** The screen that changes a question of a kind, which only the people who need it load. */
function QuestionEditor({ kind, ...props }: QuestionEditorProps & { kind: QuestionKind }) {
  return (
    <Suspense fallback={<WorkspaceSkeleton />}>
      {kind === "sql" ? <SqlQuestion {...props} /> : <BuilderQuestion {...props} />}
    </Suspense>
  );
}

/**
 * /questions/new for SQL, /questions/build and /questions/:id. Saving a new question changes the address, but
 * not the screen: its editor and its result stay.
 */
export function QuestionPage() {
  const { id = "" } = useParams();
  const {
    user: { role },
  } = useSession();
  const [created, setCreated] = useState<Question>();
  const [knownRole, setKnownRole] = useState(role);
  if (knownRole !== role) {
    setKnownRole(role);
    if (isLowerRole(role, knownRole)) {
      // The screen starts again with what the role may see, which has to be loaded.
      setCreated(undefined);
    }
  }
  // Another draft is another new question.
  const [search] = useSearchParams();
  const newKind = newKindOf(id);
  const place = newKind !== undefined ? `${id} ${search.get("draft") ?? ""}` : id;
  const [shown, setShown] = useState({ place, screen: 0 });
  if (shown.place !== place) {
    const same = created?.id === id;
    setShown({ place, screen: same ? shown.screen : shown.screen + 1 });
    if (!same) {
      setCreated(undefined);
    }
  }
  const createdKind = created?.id === id ? created.kind : undefined;
  const isNew = newKind !== undefined || createdKind !== undefined;
  const question = useResource<Question>(isNew ? undefined : `/api/questions/${encodeURIComponent(id)}`);

  return isNew ? (
    <NewQuestion key={shown.screen} kind={newKind ?? createdKind ?? "sql"} onCreated={setCreated} />
  ) : (
    <ResourceView
      resource={question}
      loading="Loading the question"
      skeleton={<WorkspaceSkeleton />}
      failed="The question could not be loaded"
      back={back}
      missing={<UnsavedQuestion key={id} name={id} />}
    >
      {(data) => <SavedQuestion key={shown.screen} question={data} onNewer={question.reload} onCreated={setCreated} />}
    </ResourceView>
  );
}

const missingAccess: Record<QuestionKind, string> = {
  sql: "Writing SQL needs the access level SQL on a connection. An administrator can give it to you.",
  builder: "Building questions needs the access level Explore on a connection. An administrator can give it to you.",
};

function NewQuestion({ kind, onCreated }: { kind: QuestionKind; onCreated: (question: Question) => void }) {
  const { user } = useSession();
  const connections = useConnections();
  const [search] = useSearchParams();
  usePageTitle("New question");
  return (
    <ResourceView
      resource={connections}
      loading="Loading the connections"
      skeleton={<WorkspaceSkeleton />}
      failed="The connections could not be loaded"
    >
      {({ connections: items }) =>
        usable(items, kind).length === 0 ? (
          <>
            <h1 className="visually-hidden">New question</h1>
            <EmptyState
              title={kind === "sql" ? "No database you can query" : "No database you can explore"}
              action={
                user.role === "administrator" ? (
                  <LinkButton to="/connections/new" variant="primary">
                    Connect a database
                  </LinkButton>
                ) : kind === "sql" && usable(items, "builder").length > 0 ? (
                  <LinkButton to={newQuestionPath("builder")} variant="primary">
                    Build a question without SQL
                  </LinkButton>
                ) : (
                  <LinkButton to="/questions">Go to the questions</LinkButton>
                )
              }
            >
              {user.role === "administrator" ? "Connect a PostgreSQL database first." : missingAccess[kind]}
            </EmptyState>
            <UnsavedQuestion name={newQuestionNames[kind]} />
          </>
        ) : (
          <QuestionEditor
            kind={kind}
            connections={usable(items, kind)}
            connectionId={search.get("connection") ?? undefined}
            continues={search.get("draft") ?? undefined}
            onCreated={onCreated}
          />
        )
      }
    </ResourceView>
  );
}

function SavedQuestion({
  question,
  onNewer,
  onCreated,
}: {
  question: Question;
  onNewer: () => void;
  onCreated: (question: Question) => void;
}) {
  const { user } = useSession();
  const connections = useConnections();
  /** Also that of the question, whose access is newer than the list. */
  const withOwn = (items: readonly ConnectionSummary[]) =>
    items.some(({ id }) => id === question.connection.id)
      ? items
      : [...items, { ...question.connection, access: question.access }];
  const { kind } = question;
  if (
    user.look !== undefined ||
    !canEdit(kind, question.access) ||
    (question.sql ?? question.definition) === undefined
  ) {
    return <QuestionView question={question} onNewer={onNewer} notice={<UnsavedQuestion name={question.id} />} />;
  }
  return (
    <ResourceView
      resource={connections}
      loading="Loading the connections"
      skeleton={<WorkspaceSkeleton />}
      failed="The connections could not be loaded"
    >
      {({ connections: items }) => (
        <QuestionEditor
          kind={kind}
          connections={withOwn(usable(items, kind))}
          question={question}
          onCreated={onCreated}
        />
      )}
    </ResourceView>
  );
}
