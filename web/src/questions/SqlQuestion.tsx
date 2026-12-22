import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";

import { describeError, toApiError } from "../api/failures";
import type { ConnectionSummary, Question } from "../api/types";
import { DeleteDialog } from "../app/DeleteDialog";
import { useSchema } from "../connections/useSchema";
import type { ResultSet } from "../results/resultSet";
import type { RunRequest } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { areSent, declarationsFor, type ParameterInput, resolveParameters } from "../sql/parameters";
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

/** The workspace of a question whose SQL this person may write. */
export function SqlQuestion({ connections, question, connectionId, continues = newDraftName, onCreated }: SqlQuestionProps) {
  const { api, user } = useSession();
  const navigate = useNavigate();
  const toast = useToast();
  const [saved, setSaved] = useState(question);
  const [restored] = useState(() => parseDraft(readDraft(user.id, question?.id ?? continues)));
  const [draft, setDraft] = useState<Draft>(() => {
    if (question !== undefined) {
      return restored ?? toDraft(question);
    }
    const wanted = connectionId ?? restored?.connectionId;
    const known = connections.find(({ id }) => id === wanted) ?? connections[0];
    return { ...(restored ?? emptyDraft), connectionId: known?.id ?? "" };
  });
  const change = (changes: Partial<Draft>) => { setDraft((current) => ({ ...current, ...changes })); };

  const [values, setValues] = useState<ParameterInput>({});
  const [view, setView] = useState<ResultView>(draft.showAs);
  const [plan, setPlan] = useState<unknown>();
  const [dialog, setDialog] = useState<"save" | "copy" | "history" | "delete">();
  /** What could not be saved, because someone else saved a newer version. */
  const [conflict, setConflict] = useState<Draft>();
  const [saving, setSaving] = useState(false);
  const { execution, start, cancel, reset } = useRun();
  const { exporting, start: startExport } = useExport();
  const schema = useSchema(draft.connectionId === "" ? undefined : draft.connectionId);

  const title = draft.name === "" ? "New question" : draft.name;
  usePageTitle(title);

  const changed = useMemo(() => isChanged(draft, saved), [draft, saved]);
  const draftName = saved?.id ?? continues;
  useEffect(() => {
    writeDraft(user.id, draftName, changed ? draft : undefined);
  }, [user.id, draftName, changed, draft]);
  useEffect(() => {
    if (restored !== undefined) {
      toast("success", "Your unsaved changes are back.");
    }
  }, [restored, toast]);

  const requestFor = (action: "run" | "export", { sql, values }: SqlRequest, sent = sql): RunRequest => ({
    path: `/api/connections/${draft.connectionId}/${action}`,
    body: { sql: sent, parameters: toParameters(sql, draft.declarations), values },
  });

  // A saved question shows its answer at once. Unsaved SQL waits for its author.
  const [answering, setAnswering] = useState(restored === undefined ? question : undefined);
  const answer = useMemo(() => {
    if (answering?.sql === undefined) {
      return undefined;
    }
    const { sql, connection } = answering;
    const { declarations } = toDraft(answering);
    const resolved = resolveParameters(declarationsFor(sql, declarations), {});
    return resolved.ok ? { connection, body: { sql, parameters: toParameters(sql, declarations), values: resolved.values } } : undefined;
  }, [answering]);
  useEffect(() => {
    if (answer !== undefined) {
      void start({ path: `/api/connections/${answer.connection.id}/run`, body: answer.body });
    }
  }, [answer, start]);
  /** What the rows on the screen are the answer to. */
  const [ran, setRan] = useState<Pick<SqlRequest, "sql" | "values">>();
  const shown = ran ?? answer?.body;

  const result = resultOf(execution);
  const suggestion = result && suggestChart(result.columns);

  /** Writes the draft, as a new question or over the saved one. Throws what the server answers. */
  async function write(next: Draft, id: string | undefined) {
    const stored = await api.request<Question>(id === undefined ? "/api/questions" : `/api/questions/${id}`, {
      method: id === undefined ? "POST" : "PUT",
      body: toQuestionInput(next, saved?.visualization),
    });
    setSaved(stored);
    // What was written meanwhile stays, as a change of the new version.
    change({
      name: stored.name,
      description: stored.description,
      showAs: next.showAs,
      chart: next.chart,
      version: stored.version,
    });
    setDialog(undefined);
    setConflict(undefined);
    toast("success", `${stored.name} was saved.`);
    if (id === undefined) {
      writeDraft(user.id, draftName, undefined);
      if (saved === undefined) {
        onCreated(stored);
      }
      await navigate(`/questions/${stored.id}`, { replace: saved === undefined });
    }
  }

  /** Saves over the known version. Returns false if someone else saved a newer one. */
  async function saveOver(next: Draft, id: string) {
    setSaving(true);
    try {
      await write(next, id);
    } catch (error) {
      const { code, status } = toApiError(error);
      if (code === "version_conflict") {
        setDialog(undefined);
        // Also what was just written in the dialog, for people who go on editing.
        change({ name: next.name, description: next.description, showAs: next.showAs, chart: next.chart });
        setConflict(next);
      } else {
        const advice = status === 404 ? ' "Save as a new question" keeps your work.' : "";
        toast("error", `The question was not saved. ${describeError(error)}${advice}`);
      }
    } finally {
      setSaving(false);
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

  function show(newest: Question) {
    setSaved(newest);
    setDraft(toDraft(newest));
    setPlan(undefined);
    setView(toDraft(newest).showAs);
    // It runs with its defaults, unless it needs a value first.
    reset();
    setValues({});
    setRan(undefined);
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
              value={draft.connectionId}
              onChange={(event) => { change({ connectionId: event.target.value }); }}
            >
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
        outdated={shown !== undefined && !areSent(declarationsFor(shown.sql, draft.declarations), values, shown.values)}
        onRun={(request) => {
          setRan(request);
          setPlan(undefined);
          if (view === "plan") {
            setView(draft.showAs);
          }
          void start(requestFor("run", request));
        }}
        onCancel={cancel}
        onSave={save}
        saving={saving}
        onExplain={(request, analyze) => {
          // The result stays: a plan is about it, not instead of it.
          const before: Execution = execution.state === "succeeded" ? execution : { state: "idle" };
          setPlan(undefined);
          void start(requestFor("run", request, explainSql(request.sql, analyze)), (outcome) => {
            const explained = readExplain(outcome, analyze);
            if ("failure" in explained) {
              return explained.failure;
            }
            setPlan(explained.plan);
            setView("plan");
            return before;
          });
        }}
        plan={plan}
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
              onClick={() => { runWhole((request) => { void startExport(requestFor("export", request)); }); }}
            />
            <IconButton icon="history" label="Your recent queries" onClick={() => { setDialog("history"); }} />
            <Menu label="Question" trigger={(props) => <IconButton {...props} icon="more" label="More for this question" />}>
              {saved !== undefined && <MenuItem onSelect={() => { setDialog("save"); }}>Name and description</MenuItem>}
              {saved !== undefined && <MenuItem onSelect={() => { setDialog("copy"); }}>Save as a new question</MenuItem>}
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
        onClose={() => { setDialog(undefined); }}
        onSave={async (next) => {
          const id = dialog === "copy" ? undefined : saved?.id;
          if (id === undefined) {
            await write({ ...next, version: undefined }, undefined);
          } else {
            await saveOver(next, id);
          }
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
          change({ sql, ...(known && ranOn !== undefined ? { connectionId: ranOn } : {}) });
        }}
        replaces={changed}
      />
      <DeleteDialog
        kind="question"
        item={dialog === "delete" && saved !== undefined ? { path: `/api/questions/${saved.id}`, name: saved.name } : undefined}
        onClose={() => { setDialog(undefined); }}
        onDeleted={() => {
          writeDraft(user.id, draftName, undefined);
          void navigate("/questions", { replace: true });
        }}
      >
        <p>Its cards on dashboards will say that the question is gone. This cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
