import { useState } from "react";
import { Link } from "react-router";

import { describeError, toApiError } from "../api/failures";
import type { DueWorkState, RunStatus, ScheduleRun, ScheduleState } from "../api/types";
import { useResource } from "../api/useResource";
import { type Page, PagedView } from "../app/PagedView";
import { ResourceView } from "../app/ResourceView";
import { DueWorkNote } from "../schedules/DueWork";
import { OwnerForm } from "../schedules/OwnerForm";
import { describeSchedule, describeTime } from "../schedules/words";
import { useSession } from "../session/session";
import { Badge, Dialog, EmptyState, IconButton, ListTable, Menu, MenuItem, Select, useToast } from "../ui";
import styles from "./activity.module.css";
import { useFilters, withQuery } from "./useFilters";

const statusNames: Record<RunStatus, string> = {
  running: "Running",
  waiting: "Tried again soon",
  succeeded: "Succeeded",
  failed: "Failed",
  canceled: "Stopped",
  replaced: "Replaced by the next",
};

const tones: Partial<Record<RunStatus, "success" | "danger" | "warning">> = {
  succeeded: "success",
  failed: "danger",
  waiting: "warning",
  replaced: "warning",
};

const RunBadge = ({ status }: { status: RunStatus }) => (
  <Badge tone={tones[status] ?? "neutral"}>{statusNames[status]}</Badge>
);

/** The name of what a schedule is about, with a link if there is a page for it. */
const Subject = ({
  item: { title, subject, paused },
}: {
  item: Pick<ScheduleState, "title" | "subject"> & Partial<Pick<ScheduleState, "paused">>;
}) =>
  paused?.by === "archive" ? (
    title
  ) : subject?.kind === "question" ? (
    <Link to={`/questions/${subject.id}`}>{title}</Link>
  ) : subject?.kind === "alert" ? (
    <Link to="/alerts">{title}</Link>
  ) : subject?.kind === "report" ? (
    <Link to="/reports">{title}</Link>
  ) : title === "" ? (
    "Unknown"
  ) : (
    title
  );

/** What runs regularly and as whom, and what happened. */
export function Schedules() {
  const schedules = useResource<{ schedules: readonly ScheduleState[]; due_work?: DueWorkState }>("/api/schedules");
  const { api } = useSession();
  const toast = useToast();
  const { get, set } = useFilters();
  const [giving, setGiving] = useState<ScheduleState>();
  const [asked, setAsked] = useState<ReadonlySet<string>>(new Set());
  const status = get("status");
  const only = get("schedule");
  const path = withQuery("/api/schedule-runs", { status, schedule_id: only });

  const change = async ({ id, title }: ScheduleState, action: "pause" | "resume") => {
    setAsked((ids) => new Set(ids).add(id));
    try {
      await api.request(`/api/schedules/${id}/${action}`, { method: "POST" });
      toast(
        "success",
        action === "pause" ? `The schedule of ${title} is paused.` : `The schedule of ${title} runs again.`,
      );
    } catch (error) {
      const failure = toApiError(error);
      toast("error", `The schedule was not changed. ${describeError(error)}`);
      if (failure.status === 403) {
        schedules.fail(failure);
      }
    }
    setAsked((ids) => new Set([...ids].filter((each) => each !== id)));
    schedules.reload();
  };

  return (
    <>
      <ResourceView resource={schedules} loading="Loading the schedules" failed="The schedules could not be loaded">
        {({ schedules: items, due_work }) => (
          <>
            {due_work !== undefined && <DueWorkNote state={due_work} />}
            {items.length === 0 ? (
              <EmptyState title="Nothing is scheduled">
                Open a question and choose Schedule in its menu. Its result is then stored and shown at once.
              </EmptyState>
            ) : (
              <ListTable
                label="Schedules"
                items={items}
                keyOf={({ id }) => id}
                columns={[
                  {
                    header: "What",
                    cell: (item) => (
                      <>
                        <Subject item={item} />
                        <span className={styles.detail}>{describeSchedule(item.schedule)}</span>
                        <span className={styles.phoneFacts}>
                          <span>{item.owner.name}</span>
                        </span>
                      </>
                    ),
                  },
                  {
                    header: "Owner",
                    cell: ({ owner }) => (
                      <>
                        {owner.name}
                        {!owner.active && (
                          <>
                            {" "}
                            <Badge tone="warning">Deactivated</Badge>
                          </>
                        )}
                      </>
                    ),
                    wideOnly: true,
                  },
                  {
                    header: "Last run",
                    cell: ({ last_run: run }) =>
                      run === null ? (
                        "Never"
                      ) : (
                        <>
                          <RunBadge status={run.status} />
                          <span className={styles.detail}>
                            {describeTime(run.scheduled_for)}
                            {run.error !== null && `. ${run.error}`}
                          </span>
                        </>
                      ),
                  },
                  {
                    header: "Next run",
                    cell: ({ paused, owner, next_run_at }) =>
                      paused !== null ? (
                        <>
                          <Badge tone="warning">Paused</Badge>
                          <span className={styles.detail}>{paused.reason}</span>
                        </>
                      ) : owner.active ? (
                        describeTime(next_run_at)
                      ) : (
                        "Paused: owner deactivated"
                      ),
                    wideOnly: true,
                  },
                  {
                    header: "Actions",
                    cell: (item) => (
                      <Menu
                        label={`Schedule of ${item.title}`}
                        trigger={(props) => (
                          <IconButton
                            {...props}
                            icon="more"
                            label={`More for the schedule of ${item.title}`}
                            pending={asked.has(item.id)}
                          />
                        )}
                      >
                        {item.paused === null ? (
                          <MenuItem
                            onSelect={() => {
                              void change(item, "pause");
                            }}
                          >
                            Pause
                          </MenuItem>
                        ) : (
                          item.paused.by !== "archive" && (
                            <MenuItem
                              onSelect={() => {
                                void change(item, "resume");
                              }}
                            >
                              Start again
                            </MenuItem>
                          )
                        )}
                        <MenuItem
                          onSelect={() => {
                            setGiving(item);
                          }}
                        >
                          Give to someone else
                        </MenuItem>
                        <MenuItem
                          onSelect={() => {
                            set("schedule", item.id);
                          }}
                        >
                          Show its runs
                        </MenuItem>
                      </Menu>
                    ),
                  },
                ]}
              />
            )}
          </>
        )}
      </ResourceView>
      <h2 className={styles.heading}>Runs</h2>
      <div className={styles.filters}>
        <Select
          name="status"
          label="Status"
          value={status}
          onChange={(event) => {
            set("status", event.target.value);
          }}
          options={[
            { value: "", label: "Every status" },
            ...Object.entries(statusNames).map(([value, label]) => ({ value, label })),
          ]}
        />
        <Select
          name="schedule"
          label="Schedule"
          value={only}
          onChange={(event) => {
            set("schedule", event.target.value);
          }}
          options={[
            { value: "", label: "Every schedule" },
            ...(schedules.data?.schedules.map(({ id, title }) => ({ value: id, label: title })) ?? []),
          ]}
        />
      </div>
      <PagedView<Page & { runs: readonly ScheduleRun[] }, ScheduleRun>
        key={path}
        path={path}
        itemsOf={({ runs }) => runs}
        loading="Loading the runs"
        failed="The runs could not be loaded"
        more="Show older ones"
      >
        {(runs) =>
          runs.length === 0 ? (
            <EmptyState title="Nothing found">No run fits this choice. Old ones are deleted after a while.</EmptyState>
          ) : (
            <ListTable
              label="Runs"
              items={runs}
              keyOf={({ id }) => id}
              columns={[
                {
                  header: "What",
                  cell: (run) => (
                    <>
                      <Subject item={run} />
                      {run.error !== null && <span className={styles.detail}>{run.error}</span>}
                    </>
                  ),
                },
                { header: "Owner", cell: ({ owner }) => owner.name, wideOnly: true },
                { header: "Status", cell: ({ status: how }) => <RunBadge status={how} /> },
                { header: "Planned for", cell: ({ scheduled_for }) => describeTime(scheduled_for) },
              ]}
            />
          )
        }
      </PagedView>
      <Dialog
        open={giving !== undefined}
        title="Give to someone else"
        onClose={() => {
          setGiving(undefined);
        }}
      >
        {giving !== undefined && (
          <OwnerForm
            schedule={giving}
            onClose={() => {
              setGiving(undefined);
            }}
            onDone={() => {
              setGiving(undefined);
              schedules.reload();
            }}
          />
        )}
      </Dialog>
    </>
  );
}
