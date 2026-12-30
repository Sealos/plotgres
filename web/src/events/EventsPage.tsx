import { useState } from "react";
import { Link } from "react-router";

import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { ChooseItem } from "../builder/ChooseItem";
import { nameOfFolder } from "../app/folders";
import { useFolders } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { PrivateMark, RowName } from "../app/RowName";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Badge, Button, ConfirmDialog, EmptyState, IconButton, ListTable, Menu, MenuItem, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { EventDialog } from "./EventDialog";
import { EventQuestionDialog } from "./EventQuestionDialog";
import styles from "./events.module.css";
import { eventQuestionsPath, type EventList, type EventQuestion, eventsPath, type WrittenEvent } from "./types";
import { EventNotes } from "./WithEvents";
import { describeArchived, describeLeftOut, whenOf } from "./words";

/** What is asked before it is deleted. */
interface Leaving {
  path: string;
  name: string;
  isQuestion: boolean;
  /** Whether people without an account see it. */
  isOutside: boolean;
}

/** What happened, for the charts over time. Everybody reads the list, and editors change it. */
export function EventsPage() {
  usePageTitle("Event markers");
  const { api, user } = useSession();
  const toast = useToast();
  const { folders } = useFolders();
  const list = useResource<EventList>(eventsPath);
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<WrittenEvent | "new">();
  const [about, setAbout] = useState<Named | EventQuestion>();
  const [leaving, setLeaving] = useState<Leaving>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const canEdit = user.role !== "viewer";
  const buttons = canEdit && (
    <>
      <ChooseItem
        kind="questions"
        onChoose={setAbout}
        trigger={(props) => (
          <Button {...props} icon="questions">
            From a question
          </Button>
        )}
      />
      <LinkButton to="/events/addresses" icon="link">
        From a program
      </LinkButton>
      <Button
        variant="primary"
        icon="plus"
        onClick={() => {
          setEditing("new");
        }}
      >
        New event
      </Button>
    </>
  );

  async function remove({ path, name }: Leaving) {
    setPending(true);
    try {
      await api.request(path, { method: "DELETE" });
      toast("success", `${name} was removed.`);
      setLeaving(undefined);
      setError(undefined);
      list.reload();
    } catch (failure) {
      setError(describeError(failure));
    }
    setPending(false);
  }

  const menu = (name: string, onEdit: () => void, isQuestion: boolean, path: string, isOutside = false) =>
    canEdit && (
      <Menu label={name} trigger={(props) => <IconButton {...props} icon="more" label={`More for ${name}`} />}>
        <MenuItem onSelect={onEdit}>Change</MenuItem>
        <MenuItem
          danger
          onSelect={() => {
            setLeaving({ path, name, isQuestion, isOutside });
          }}
        >
          {isQuestion ? "Remove" : "Delete"}
        </MenuItem>
      </Menu>
    );

  return (
    <>
      <PageHeader
        title="Event markers"
        actions={list.data !== undefined && list.data.events.length + list.data.questions.length > 0 && buttons}
      >
        {(list.data?.events.length ?? 0) > 0 && (
          <SearchField label="Search events" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      <ResourceView resource={list} loading="Loading the events" failed="The events could not be loaded">
        {({ events, more, more_from_programs: moreFromPrograms, questions, archived_questions: archived }) => {
          const note = <EventNotes notes={describeArchived(archived)} />;
          if (events.length + questions.length === 0) {
            return (
              <>
                {note}
                <EmptyState title="No events yet" action={buttons}>
                  An event says what happened on a day: a release, a new price, a campaign. Charts over time show it as
                  a line.
                </EmptyState>
              </>
            );
          }
          const found = events.filter(({ name, description, author, folder_id: folder }) =>
            matches(search, name, description, author.name, nameOfFolder(folders, folder)),
          );
          return (
            <>
              {note}
              {questions.length > 0 && (
                <section className={styles.section} aria-labelledby="events-questions">
                  <h2 id="events-questions">From questions</h2>
                  <ListTable
                    label="Questions with events"
                    items={questions}
                    keyOf={({ id }) => id}
                    columns={[
                      {
                        header: "Question",
                        cell: (each) => (
                          <RowName icon="questions">
                            <Link to={`/questions/${each.question.id}`}>{each.question.name}</Link>
                            <PrivateMark item={each} />
                          </RowName>
                        ),
                      },
                      {
                        header: "Columns",
                        wideOnly: true,
                        cell: ({ time_column: time, name_column: name }) => `${time}, ${name}`,
                      },
                      {
                        header: "Folder",
                        wideOnly: true,
                        cell: ({ folder_id: folder }) => nameOfFolder(folders, folder),
                      },
                      {
                        header: "Actions",
                        headerHidden: true,
                        cell: (each) =>
                          menu(
                            each.question.name,
                            () => {
                              setAbout(each);
                            },
                            true,
                            `${eventQuestionsPath}/${each.id}`,
                          ),
                      },
                    ]}
                  />
                </section>
              )}
              {found.length === 0 ? (
                events.length > 0 && (
                  <EmptyState title="Nothing found">
                    No event has these words in its name, its description or its folder.
                  </EmptyState>
                )
              ) : (
                <ListTable
                  label="Events"
                  items={found}
                  keyOf={({ id }) => id}
                  columns={[
                    {
                      header: "Event",
                      cell: (event) => (
                        <>
                          {event.name}
                          <PrivateMark item={event} />
                          {event.outside && (
                            <>
                              {" "}
                              <Badge tone="warning">Public</Badge>
                            </>
                          )}
                          {event.description !== "" && <span className={styles.detail}>{event.description}</span>}
                        </>
                      ),
                    },
                    { header: "When", cell: whenOf },
                    {
                      header: "Folder",
                      wideOnly: true,
                      cell: ({ folder_id: folder }) => nameOfFolder(folders, folder),
                    },
                    { header: "By", wideOnly: true, cell: ({ author }) => author.name },
                    {
                      header: "Actions",
                      headerHidden: true,
                      cell: (event) =>
                        menu(
                          event.name,
                          () => {
                            setEditing(event);
                          },
                          false,
                          `${eventsPath}/${event.id}`,
                          event.outside,
                        ),
                    },
                  ]}
                />
              )}
              <EventNotes notes={describeLeftOut({ events, more, more_from_programs: moreFromPrograms })} />
            </>
          );
        }}
      </ResourceView>
      <EventDialog
        event={editing}
        onClose={() => {
          setEditing(undefined);
        }}
        onSaved={list.reload}
      />
      <EventQuestionDialog
        about={about}
        onClose={() => {
          setAbout(undefined);
        }}
        onSaved={list.reload}
      />
      <ConfirmDialog
        open={leaving !== undefined}
        danger
        title={leaving?.isQuestion === true ? `Show no events from ${leaving.name}?` : `Delete ${leaving?.name ?? ""}?`}
        confirmLabel={leaving?.isQuestion === true ? "Remove" : "Delete event"}
        pending={pending}
        error={error}
        onCancel={() => {
          setLeaving(undefined);
          setError(undefined);
        }}
        onConfirm={() => {
          if (leaving !== undefined) {
            void remove(leaving);
          }
        }}
      >
        {leaving?.isQuestion === true
          ? "Its rows are no events any more. The question stays."
          : `Charts do not show it any more${leaving?.isOutside === true ? ", also those that people without an account see" : ""}. This cannot be undone.`}
      </ConfirmDialog>
    </>
  );
}
