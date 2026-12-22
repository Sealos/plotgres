import { useState } from "react";
import { Link } from "react-router";

import type { QuestionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { SearchField } from "../app/SearchField";
import { matches } from "../app/search";
import { TimeAgo } from "../app/TimeAgo";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Badge, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { UnlistedSql } from "./UnsavedSql";
import { visualizationNames } from "./visualization";

export function QuestionsPage() {
  usePageTitle("Questions");
  const { user } = useSession();
  const questions = useResource<{ questions: readonly QuestionSummary[] }>("/api/questions");
  const { data: connections } = useConnections();
  const [search, setSearch] = useState("");
  const [deleting, setDeleting] = useState<QuestionSummary>();
  const canWrite = connections?.connections.some(({ access }) => access === "sql") === true;

  const columns: ListColumn<QuestionSummary>[] = [
    { header: "Name", cell: ({ id, name }) => <Link to={`/questions/${id}`}>{name}</Link> },
    { header: "Shown as", cell: ({ visualization_type }) => <Badge>{visualizationNames[visualization_type]}</Badge>, wideOnly: true },
    { header: "Connection", cell: ({ connection }) => connection.name },
    { header: "Author", cell: ({ created_by }) => created_by.name, wideOnly: true },
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
  ];
  if (canWrite) {
    columns.push({
      header: "Actions",
      cell: (question) =>
        question.access === "sql" && (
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
        actions={canWrite && <LinkButton to="/questions/new" icon="plus">New question</LinkButton>}
      />
      {questions.data !== undefined && <UnlistedSql listed={questions.data.questions} />}
      <ResourceView resource={questions} loading="Loading the questions" failed="The questions could not be loaded">
        {({ questions: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState
                title="No questions yet"
                action={canWrite && <LinkButton to="/questions/new" variant="primary">Write the first one</LinkButton>}
              >
                {canWrite
                  ? "A question is a saved query with a table or a chart. Dashboards are made of them."
                  : "Nobody has saved a question that you may see."}
              </EmptyState>
            );
          }
          const found = items.filter(({ name, description, connection }) => matches(search, name, description, connection.name));
          return (
            <>
              <SearchField label="Search questions" value={search} onChange={setSearch} />
              {found.length === 0 ? (
                <EmptyState title="Nothing found">No question has these words in its name or description.</EmptyState>
              ) : (
                <ListTable label="Questions" items={found} keyOf={({ id }) => id} columns={columns} />
              )}
            </>
          );
        }}
      </ResourceView>
      <DeleteDialog
        kind="question"
        item={deleting && { path: `/api/questions/${deleting.id}`, name: deleting.name }}
        onClose={() => { setDeleting(undefined); }}
        onDeleted={() => {
          if (deleting !== undefined) {
            writeDraft(user.id, deleting.id, undefined);
          }
          questions.reload();
        }}
      >
        <p>Its cards on dashboards will say that the question is gone. This cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
