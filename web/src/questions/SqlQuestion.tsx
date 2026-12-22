import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import { describeError, toApiError } from "../api/failures";
import type { ConnectionSummary, Question } from "../api/types";
import { DeleteDialog } from "../app/DeleteDialog";
import { settle, useLatest, usePageNavigate } from "../app/late";
import { useSchema } from "../connections/useSchema";
import type { ResultSet } from "../results/resultSet";
import { type Answer, answerFor, type Asked, outdatedBy } from "../runs/answer";
import type { RunRequest } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { dropDraft, readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { useKeepDraft } from "../session/useKeepDraft";
import { declarationsFor, type ParameterInput, resolveParameters } from "../sql/parameters";
import { Badge, IconButton, Menu, MenuItem, useToast } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import type { Execution } from "../workspace/execution";
import type { ResultView } from "../workspace/QuestionWorkspace";
import { type SqlRequest, SqlWorkspace } from "../workspace/SqlWorkspace";
import { ChartPane } from "./ChartPane";
import { ConflictDialog } from "./ConflictDialog";
import { type Draft, emptyDraft, isChanged, newDraftName, parseDraft, toDraft, toParameters, toQuestionInput } from "./draft";
import { explainSql, readExplain } from "./explain";
import { HistoryDialog } from "./HistoryDialog";
import { QuestionDialog } from "./QuestionDialog";
import styles from "./SqlQuestion.module.css";
import { suggestChart } from "./visualization";

interface SqlQuestionProps {
  /** Those on which this person may write SQL. */
  connections: readonly ConnectionSummary[];
  /** The saved question. Absent for a new one. */
  question?: Question;
  /** Where a new question starts. */
  connectionId?: string | undefined;
  /** The unsaved SQL that a new question continues, by the name of its draft. */
  continues?: string | undefined;
  /** Called when a new question got its address, before going there. */
  onCreated: (question: Question) => void;
}

function resultOf(execution: Execution): ResultSet | undefined {
  return "result" in execution ? execution.result : undefined;
}

/** Applies what was saved in the dialog. A chart that somebody changed meanwhile is also how they want to see it. */
const settleDraft = (current: Draft, sent: Draft, { name, description, showAs, chart }: Draft): Draft =>
  settle(current, sent, { name, description, ...(current.chart === sent.chart ? { showAs, chart } : {}) });

/** The workspace of a question whose SQL this person may write. */
export function SqlQuestion({ connections, question, connectionId, continues = newDraftName, onCreated }: SqlQuestionProps) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const toast = useToast();
  const [saved, setSaved] = useState(question);
  const [restored] = useState(() => parseDraft(readDraft(user.id, question?.id ?? continues)));
  const [draft, setDraft] = useState<Draft>(() => {
    if (question !== undefined) {
      return restored ?? toDraft(question);
    }
    const known = connections.find(({ id }) => id === connectionId)?.id;
    // Not another one in place of that for which the SQL was written.
    const written = restored?.connectionId === "" ? undefined : restored?.connectionId;
    return { ...(restored ?? emptyDraft), connectionId: known ?? written ?? connections[0]?.id ?? "" };
  });
  const change = (changes: Partial<Draft>) => { setDraft((current) => ({ ...current, ...changes })); };
  const [, setSearch] = useSearchParams();
  const changeConnection = (id: string) => {
    change({ connectionId: id });
    if (saved === undefined) {
      // Otherwise a reload would go back to the connection in the address.
      setSearch((search) => {
        search.set("connection", id);
        return search;
      }, { replace: true });
    }
  };

  const [values, setValues] = useState<ParameterInput>({});
  const [view, setView] = useState<ResultView>(draft.showAs);
  const [plan, setPlan] = useState<{ plan: unknown; about: Asked }>();
  const [dialog, setDialog] = useState<"save" | "copy" | "history" | "delete">();
  /** What could not be saved, because someone else saved a newer version. */
  const [conflict, setConflict] = useState<Draft>();
  const [saving, setSaving] = useState(false);
  const { answer, start, cancel, reset } = useRun();
  const writing = useLatest();
  const { exporting, start: startExport } = useExport();
  /** Undefined if it was deleted, or this person may not write SQL on it any more. */
  const connection = connections.find(({ id }) => id === draft.connectionId);
  const schema = useSchema(connection?.id);

  const title = draft.name === "" ? "New question" : draft.name;
  usePageTitle(title);

  const changed = useMemo(() => isChanged(draft, saved), [draft, saved]);
  const draftName = saved?.id ?? continues;
  useKeepDraft(draftName, changed ? draft : undefined);
  const [welcome] = useState(() => {
    if (restored === undefined) {
      return undefined;
    }
    return connection === undefined
      ? "Your unsaved changes are back. Their connection was deleted, or you may not write SQL on it any more, so choose another one."
      : "Your unsaved changes are back.";
  });
  useEffect(() => {
    if (welcome !== undefined) {
      toast("success", welcome);
    }
  }, [welcome, toast]);

  const requestFor = (action: "run" | "export", { sql, values }: SqlRequest, sent = sql): RunRequest => ({
    path: `/api/connections/${draft.connectionId}/${action}`,
    body: { sql: sent, parameters: toParameters(sql, draft.declarations), values },
  });

  // A saved question shows its answer at once. Unsaved SQL waits for its author.
  const [answering, setAnswering] = useState(restored === undefined ? question : undefined);
  const first = useMemo(() => {
    if (answering?.sql === undefined) {
      return undefined;
    }
    const { sql, connection } = answering;
    const { declarations } = toDraft(answering);
    const resolved = resolveParameters(declarationsFor(sql, declarations), {});
    if (!resolved.ok) {
      return undefined;
    }
    const { values } = resolved;
    return {
      request: { path: `/api/connections/${connection.id}/run`, body: { sql, parameters: toParameters(sql, declarations), values } },
      about: { connectionId: connection.id, query: sql, values },
    };
  }, [answering]);
  useEffect(() => {
    if (first !== undefined) {
      void start(first.request, first.about);
    }
  }, [first, start]);

  // The rows and the plan stay while the screen changes, so what they are about is compared with it.
  const asking = {
    connectionId: draft.connectionId,
    query: draft.sql,
    declarations: declarationsFor(draft.sql, draft.declarations),
    values,
  };
  const aboutOf = (request: SqlRequest): Asked => ({ connectionId: draft.connectionId, query: draft.sql, values: request.values });
  const { execution, outdated } = answerFor(answer, asking);
  const planOutdated = plan && outdatedBy(plan.about, asking);

  const result = resultOf(execution);
  const suggestion = useMemo(() => result && suggestChart(result), [result]);

  /** Calls `action` if the connection can be used. */
  const onConnection = (action: () => void) => {
    if (connection === undefined) {
      toast("error", "The connection of this SQL was deleted, or you may not write SQL on it any more. Choose another connection first.");
    } else {
      action();
    }
  };

  /** Writes the draft, as a new question or over the saved one. Throws what the server answers. */
  async function write(next: Draft, id: string | undefined) {
    const signal = writing.begin();
    setSaving(true);
    let stored: Question;
    try {
      stored = await api.request<Question>(id === undefined ? "/api/questions" : `/api/questions/${id}`, {
        method: id === undefined ? "POST" : "PUT",
        body: toQuestionInput(next, saved?.visualization),
      });
    } finally {
      setSaving(false);
    }
    toast("success", `${stored.name} was saved.`);
    if (signal.aborted) {
      // The person left. What they wrote after this was sent is still unsaved.
      dropDraft(user.id, draftName, draft);
      return;
    }
    setSaved(stored);
    // What was changed meanwhile stays, as a change of the new version.
    setDraft((current) => ({
      ...settleDraft(current, draft, { ...next, name: stored.name, description: stored.description }),
      version: stored.version,
    }));
    setConflict(undefined);
    if (id === undefined) {
      writeDraft(user.id, draftName, undefined);
      if (saved === undefined) {
        onCreated(stored);
      }
      await navigate(`/questions/${stored.id}`, { replace: saved === undefined });
    }
  }

  /** Saves over the known version. Returns whether the dialog with the name is done. */
  async function saveOver(next: Draft, id: string) {
    try {
      await write(next, id);
      return true;
    } catch (error) {
      const { code, status } = toApiError(error);
      if (code === "version_conflict") {
        // Also what was just written in the dialog, for people who go on editing.
        setDraft((current) => settleDraft(current, draft, next));
        setConflict(next);
        return true;
      }
      const advice = status === 404 ? ' "Save as a new question" keeps your work.' : "";
      toast("error", `The question was not saved. ${describeError(error)}${advice}`);
      return false;
    }
  }

  function save() {
    if (saved === undefined) {
      setDialog("save");
    } else if (changed) {
      void saveOver(draft, saved.id);
    } else {
      toast("success", "There is nothing new to save.");
    }
  }

  /** Shows a version without what this person changed. */
  function show(newest: Question) {
    setSaved(newest);
    setDraft(toDraft(newest));
    setPlan(undefined);
    setView(toDraft(newest).showAs);
    // It runs with its defaults, unless it needs a value first.
    reset();
    setValues({});
    setAnswering(newest);
  }

  const runWhole = (action: (request: SqlRequest) => void) => {
    const resolved = resolveParameters(declarationsFor(draft.sql, draft.declarations), values);
    if (resolved.ok) {
      action({ sql: draft.sql, from: 0, values: resolved.values });
    } else {
      toast("error", "Some parameters need a value first.");
    }
  };

  return (
    <>
      <SqlWorkspace
        title={title}
        questionId={saved?.id}
        startWriting={question === undefined}
        subtitle={
          <span className={styles.subtitle}>
            <select
              aria-label="Connection"
              className={styles.connection}
              value={connection?.id ?? ""}
              aria-invalid={connection === undefined}
              onChange={(event) => { changeConnection(event.target.value); }}
            >
              {connection === undefined && <option value="" disabled>Choose a connection</option>}
              {connections.map(({ id, name }) => <option key={id} value={id}>{name}</option>)}
            </select>
            {changed && <Badge tone="accent">Not saved</Badge>}
          </span>
        }
        sql={draft.sql}
        onSqlChange={(sql) => { change({ sql }); }}
        schema={schema}
        declarations={draft.declarations}
        onDeclarationsChange={(declarations) => { change({ declarations }); }}
        values={values}
        onValuesChange={setValues}
        execution={execution}
        outdated={outdated}
        onRun={(request) => {
          onConnection(() => {
            setPlan(undefined);
            if (view === "plan") {
              setView(draft.showAs);
            }
            void start(requestFor("run", request), aboutOf(request));
          });
        }}
        onCancel={cancel}
        onSave={() => { onConnection(save); }}
        saving={saving}
        onExplain={(request, analyze) => {
          onConnection(() => {
            // The result stays: a plan is about it, not instead of it.
            const before: Answer = answer.execution.state === "succeeded" ? answer : { execution: { state: "idle" } };
            const about = aboutOf(request);
            setPlan(undefined);
            void start(requestFor("run", request, explainSql(request.sql, analyze)), about, (outcome) => {
              const explained = readExplain(outcome, analyze);
              if ("failure" in explained) {
                return { execution: explained.failure, about };
              }
              setPlan({ plan: explained.plan, about });
              setView("plan");
              return before;
            });
          });
        }}
        plan={planOutdated === "connection" ? undefined : plan?.plan}
        planOutdated={planOutdated}
        view={view}
        onViewChange={setView}
        chart={(rows) => (
          <ChartPane
            result={rows}
            label={title}
            chart={draft.chart}
            onChange={(chart) => { change({ chart, showAs: "chart" }); }}
          />
        )}
        actions={
          <>
            <IconButton
              icon="download"
              label="Export as CSV"
              pending={exporting}
              onClick={() => { onConnection(() => { runWhole((request) => { void startExport(requestFor("export", request)); }); }); }}
            />
            <IconButton icon="history" label="Your recent queries" onClick={() => { setDialog("history"); }} />
            <Menu label="Question" trigger={(props) => <IconButton {...props} icon="more" label="More for this question" />}>
              {saved !== undefined && <MenuItem onSelect={() => { onConnection(() => { setDialog("save"); }); }}>Name and description</MenuItem>}
              {saved !== undefined && <MenuItem onSelect={() => { onConnection(() => { setDialog("copy"); }); }}>Save as a new question</MenuItem>}
              {changed && (
                <MenuItem
                  onSelect={() => {
                    if (saved === undefined) {
                      setDraft({ ...emptyDraft, connectionId: draft.connectionId });
                    } else {
                      setDraft(toDraft(saved));
                    }
                  }}
                >
                  {saved === undefined ? "Start again" : "Discard changes"}
                </MenuItem>
              )}
              <MenuItem onSelect={() => { void navigate("/questions"); }}>All questions</MenuItem>
              {saved !== undefined && <MenuItem danger onSelect={() => { setDialog("delete"); }}>Delete</MenuItem>}
            </Menu>
          </>
        }
      />
      <QuestionDialog
        open={dialog === "save" || dialog === "copy"}
        title={saved === undefined || dialog === "copy" ? "Save as a new question" : "Name and description"}
        draft={dialog === "copy" ? { ...draft, name: `${draft.name} (copy)` } : draft}
        shownAs={saved === undefined && view === "chart" && suggestion !== undefined ? "chart" : draft.showAs}
        chart={draft.chart ?? suggestion}
        saving={saving}
        onClose={() => { setDialog(undefined); }}
        onSave={async (next) => {
          const id = dialog === "copy" ? undefined : saved?.id;
          if (id === undefined) {
            await write({ ...next, version: undefined }, undefined);
            return true;
          }
          return saveOver(next, id);
        }}
      />
      <ConflictDialog
        questionId={saved?.id}
        mine={conflict}
        onClose={() => { setConflict(undefined); }}
        onLoad={(newest) => {
          setConflict(undefined);
          show(newest);
        }}
        onOverwrite={(next) => write(next, saved?.id)}
        onSaveCopy={(next) => write({ ...next, name: `${next.name} (copy)`, version: undefined }, undefined)}
      />
      <HistoryDialog
        open={dialog === "history"}
        onClose={() => { setDialog(undefined); }}
        onChoose={({ sql, connectionId: ranOn }) => {
          setDialog(undefined);
          const known = connections.some(({ id }) => id === ranOn);
          change({ sql });
          if (known && ranOn !== undefined) {
            changeConnection(ranOn);
          }
        }}
        replaces={changed}
      />
      <DeleteDialog
        kind="question"
        item={dialog === "delete" && saved !== undefined ? { path: `/api/questions/${saved.id}`, name: saved.name } : undefined}
        onClose={() => { setDialog(undefined); }}
        onDeleted={() => {
          // The draft as it was when the person confirmed.
          dropDraft(user.id, draftName, draft);
          if (readDraft(user.id, draftName) === null) {
            void navigate("/questions", { replace: true });
          } else {
            toast("success", 'What you wrote meanwhile is still here. "Save as a new question" keeps it.');
          }
        }}
      >
        <p>Its cards on dashboards will say that the question is gone. This cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
