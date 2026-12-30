import { lazy, Suspense, use, useState } from "react";
import { Link, useSearchParams } from "react-router";

import type { QuestionKind, QuestionSummary } from "../api/types";
import { ActiveFilters, PhoneFilters } from "../app/ActiveFilters";
import { useConnections } from "../app/connections";
import { NoAccess } from "../connections/NoAccess";
import { ItemMenu, useItemActions } from "../library/ItemActions";
import {
  FacetsContext,
  readFacets,
  useFolders,
  useQuestions,
  visualizationIcons,
  visualizationNames,
} from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { MoreItems } from "../app/MoreItems";
import { useFiltered } from "../app/pages";
import { readRecent } from "../app/recent";
import { ResourceView } from "../app/ResourceView";
import { PrivateMark, RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { Tags } from "../app/Tags";
import { TimeAgo } from "../app/TimeAgo";
import { useListSearch } from "../app/useListSearch";
import { canEdit, newQuestionPath } from "../connections/access";
import { hasDrafts } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { EmptyState, type ListColumn, ListTable, LoadingState, useVeryWide, useWide } from "../ui";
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
  const { folders } = useFolders();
  const [search, setSearch] = useListSearch();
  const { act, dialogs } = useItemActions();
  const can = (kind: QuestionKind) =>
    user.look === undefined && connections?.connections.some(({ access }) => canEdit(kind, access)) === true;
  // Who may write SQL may also build.
  const canCreate = can("builder");
  const needsConnection =
    user.role === "administrator" && user.look === undefined && connections?.connections.length === 0;

  // Beside the list, one question says more about itself.
  const hasPreview = useVeryWide();
  const wide = useWide();
  const [marked, setMarked] = useState<string>();

  const [recent] = useState(() => readRecent(user.id));
  const offered = use(FacetsContext);
  const listed = useFiltered("questions", facets, folders, search, recent);

  const columns: ListColumn<QuestionSummary>[] = [
    {
      header: "Name",
      cell: (item) => (
        <RowName
          icon={visualizationIcons[item.visualization_type]}
          kind={visualizationNames[item.visualization_type]}
          detail={item.description}
        >
          <Link to={`/questions/${item.id}`}>{item.name}</Link>
          <PrivateMark item={item} />
        </RowName>
      ),
    },
    // The preview has these too.
    ...(hasPreview
      ? []
      : [
          {
            header: "Shown as",
            cell: ({ visualization_type }: QuestionSummary) => visualizationNames[visualization_type],
            wideOnly: true,
            needs: 40 as const,
          },
        ]),
    // What is the same for all of them tells nothing.
    ...((offered?.connections.length ?? 0) > 1
      ? [{ header: "Connection", cell: ({ connection }: QuestionSummary) => connection.name, wideOnly: true }]
      : []),
    ...(!hasPreview && (offered?.authors.length ?? 0) > 1
      ? [
          {
            header: "Author",
            cell: ({ created_by }: QuestionSummary) => created_by.name,
            wideOnly: true,
            needs: 52 as const,
          },
        ]
      : []),
    ...((offered?.tags.length ?? 0) > 0
      ? [
          {
            header: "Tags",
            cell: ({ tags }: QuestionSummary) => <Tags tags={tags} />,
            wideOnly: true,
            needs: 52 as const,
          },
        ]
      : []),
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true, needs: 26 },
  ];
  columns.push({
    header: "Actions",
    headerHidden: true,
    cell: (item) => <ItemMenu item={item} onAct={act} />,
  });

  return (
    <>
      <PageHeader
        title="Questions"
        actions={
          // Phones have these below the page.
          wide &&
          canCreate && (
            <>
              {can("sql") && <LinkButton to={newQuestionPath("sql")}>Write SQL</LinkButton>}
              <LinkButton to={newQuestionPath("builder")} variant="primary" icon="plus">
                New question
              </LinkButton>
            </>
          )
        }
      >
        {questions.data !== undefined && questions.data.questions.length > 0 && (
          <SearchField label="Search questions" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      {questions.data !== undefined && hasDrafts() && (
        <Suspense>
          <UnlistedQuestions />
        </Suspense>
      )}
      {!wide && <PhoneFilters offered={offered} folders={folders} />}
      <ActiveFilters facets={facets} folders={folders} offered={offered} />
      <ResourceView resource={questions} loading="Loading the questions" failed="The questions could not be loaded">
        {({ questions: items }) => {
          if (items.length === 0 && user.role !== "administrator" && connections?.connections.length === 0) {
            return (
              <EmptyState title="No access to data yet">
                <NoAccess />
              </EmptyState>
            ); // There can be questions.
          }
          if (items.length === 0) {
            return needsConnection ? (
              <EmptyState
                title="Start with a database"
                action={
                  <LinkButton to="/connections/new" variant="primary">
                    Connect a database
                  </LinkButton>
                }
              >
                Connect a PostgreSQL database, and then ask the first question about it.
              </EmptyState>
            ) : (
              <EmptyState
                title="No questions yet"
                action={
                  canCreate && (
                    <LinkButton to={newQuestionPath("builder")} variant="primary">
                      Ask the first one
                    </LinkButton>
                  )
                }
              >
                {canCreate
                  ? "Choose a table, then filter and summarize it. You get a table or a chart that you can put on a dashboard."
                  : "There are no saved questions that you can see."}
              </EmptyState>
            );
          }
          const { items: found, groups } = listed;
          if (found === undefined) {
            return <MoreItems list={listed} failed="The questions could not be loaded" />;
          }
          if (found.length === 0) {
            return <EmptyState title="Nothing found">No question fits the search and the filters.</EmptyState>;
          }
          const shown =
            [...(groups?.[0]?.items ?? []), ...found].find(({ id }) => id === marked) ??
            groups?.[0]?.items[0] ??
            found[0];
          const list = (
            <>
              <ListTable
                label="Questions"
                items={found}
                groups={groups}
                keyOf={({ id }) => id}
                columns={columns}
                edge
                onEnd={listed.onEnd}
                {...(hasPreview ? { marked: shown?.id, onMark: setMarked } : {})}
              />
              <MoreItems list={listed} failed="The questions could not be loaded" />
            </>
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
          ) : (
            list
          );
        }}
      </ResourceView>
      {dialogs}
    </>
  );
}
