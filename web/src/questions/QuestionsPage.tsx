import { lazy, Suspense, useState } from "react";
import { Link, useSearchParams } from "react-router";

import type { QuestionKind, QuestionSummary } from "../api/types";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { fits, readFacets, useQuestions, visualizationIcons, visualizationNames, withoutQuestion } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { groupByRecent, readRecent } from "../app/recent";
import { ResourceView } from "../app/ResourceView";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { canEdit, newQuestionPath } from "../connections/access";
import { hasDrafts, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { EmptyState, IconButton, type ListColumn, ListTable, LoadingState, Menu, MenuItem, useVeryWide, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import styles from "./QuestionsPage.module.css";

// Few people have some, and it needs all that a question can be.
const UnlistedQuestions = lazy(async () => ({ default: (await import("./UnsavedQuestion")).UnlistedQuestions }));
const QuestionPreview = lazy(async () => ({ default: (await import("./QuestionPreview")).QuestionPreview }));

export function QuestionsPage() {
  usePageTitle("Questions");
  const { user } = useSession();
  const questions = useQuestions();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const { data: connections } = useConnections();
  const [search, setSearch] = useState("");
  const [deleting, setDeleting] = useState<QuestionSummary>();
  const can = (kind: QuestionKind) => connections?.connections.some(({ access }) => canEdit(kind, access)) === true;
  // Who may write SQL may also build.
  const canCreate = can("builder");

  // Beside the list, one question says more about itself.
  const hasPreview = useVeryWide();
  const wide = useWide();
  const [marked, setMarked] = useState<string>();

  const [recent] = useState(() => readRecent(user.id));
  const all = questions.data?.questions ?? [];
  const differs = (idOf: (question: QuestionSummary) => string) => new Set(all.map(idOf)).size > 1;

  const columns: ListColumn<QuestionSummary>[] = [
    {
      header: "Name",
      cell: ({ id, name, description, visualization_type }) => (
        <RowName icon={visualizationIcons[visualization_type]} detail={description}><Link to={`/questions/${id}`}>{name}</Link></RowName>
      ),
    },
    // The preview has these too.
    ...(hasPreview ? [] : [{ header: "Shown as", cell: ({ visualization_type }: QuestionSummary) => visualizationNames[visualization_type], wideOnly: true }]),
    // What is the same for all of them tells nothing.
    ...(differs(({ connection }) => connection.id) ? [{ header: "Connection", cell: ({ connection }: QuestionSummary) => connection.name, wideOnly: true }] : []),
    ...(!hasPreview && differs(({ created_by }) => created_by.id) ? [{ header: "Author", cell: ({ created_by }: QuestionSummary) => created_by.name, wideOnly: true }] : []),
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
  ];
  if (canCreate) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      cell: (question) =>
        canEdit(question.kind, question.access) && (
          <Menu
            label={`Actions for ${question.name}`}
            trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${question.name}`} />}
          >
            <MenuItem danger onSelect={() => { setDeleting(question); }}>Delete</MenuItem>
          </Menu>
        ),
    });
  }

  return (
    <>
      <PageHeader
        title="Questions"
        actions={
          // Phones have these below the page.
          wide && canCreate && (
            <>
              {can("sql") && <LinkButton to={newQuestionPath("sql")}>Write SQL</LinkButton>}
              <LinkButton to={newQuestionPath("builder")} variant="primary" icon="plus">New question</LinkButton>
            </>
          )
        }
      >
        {questions.data !== undefined && questions.data.questions.length > 0 && (
          <SearchField label="Search questions" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      {questions.data !== undefined && hasDrafts() && <Suspense><UnlistedQuestions listed={questions.data.questions} /></Suspense>}
      <ResourceView resource={questions} loading="Loading the questions" failed="The questions could not be loaded">
        {({ questions: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState
                title="No questions yet"
                action={canCreate && <LinkButton to={newQuestionPath("builder")} variant="primary">Ask the first one</LinkButton>}
              >
                {canCreate
                  ? "Choose a table, then filter and summarize it. The answer is a table or a chart, and dashboards are made of them."
                  : "Nobody has saved a question that you may see."}
              </EmptyState>
            );
          }
          const found = items.filter((item) => fits(item, facets) && matches(search, item.name, item.description, item.connection.name));
          if (found.length === 0) {
            return <EmptyState title="Nothing found">No question fits the search and the filters.</EmptyState>;
          }
          const groups = groupByRecent(found, "questions", recent);
          const shown = found.find(({ id }) => id === marked) ?? groups?.[0]?.items[0] ?? found[0];
          const list = (
            <ListTable
              label="Questions"
              items={found}
              groups={groups}
              keyOf={({ id }) => id}
              columns={columns}
              edge
              {...(hasPreview ? { marked: shown?.id, onMark: setMarked } : {})}
            />
          );
          return hasPreview && shown !== undefined ? (
            <div className={styles.catalog}>
              <div className={styles.found}>{list}</div>
              <aside aria-label="Preview" className={styles.preview}>
                <Suspense fallback={<LoadingState>Loading the preview</LoadingState>}>
                  <QuestionPreview key={shown.id} question={shown} />
                </Suspense>
              </aside>
            </div>
          ) : list;
        }}
      </ResourceView>
      <DeleteDialog
        kind="question"
        item={deleting && { path: `/api/questions/${deleting.id}`, name: deleting.name }}
        onClose={() => { setDeleting(undefined); }}
        onDeleted={() => {
          if (deleting !== undefined) {
            writeDraft(user.id, deleting.id, undefined);
            withoutQuestion(questions, deleting.id);
          }
          questions.reload();
        }}
      >
        <p>Its cards on dashboards will say that the question is gone. This cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
