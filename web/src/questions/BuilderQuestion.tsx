import { type KeyboardEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { describeError } from "../api/failures";
import type { Parameter, Question } from "../api/types";
import { usePageNavigate } from "../app/late";
import { BuilderPanel } from "../builder/BuilderPanel";
import { type Definition, parametersOf } from "../builder/definition";
import { SqlPreview } from "../builder/SqlPreview";
import { useChoices, useCompiled } from "../builder/useBuilder";
import { canEdit, newQuestionPath } from "../connections/access";
import { useSchema } from "../connections/useSchema";
import { ParameterInputs } from "../editor/Parameters";
import { answerFor, type Asked } from "../runs/answer";
import type { RunRequest } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { type ParameterInput, resolveParameters } from "../sql/parameters";
import { Button, EmptyState, MenuItem, useToast } from "../ui";
import { resultOf } from "../workspace/execution";
import { QuestionWorkspace, type ResultView } from "../workspace/QuestionWorkspace";
import { ChartPane } from "./ChartPane";
import {
  type BuilderDraft,
  convertedDraftName,
  declarationsForPast,
  declarationsOf,
  emptyBuilderDraft,
  emptyDraft,
  parametersToSend,
  type SqlDraft,
  toBuilderDraft,
} from "./draft";
import { HistoryDialog } from "./HistoryDialog";
import { QuestionDialogs, QuestionMenu, QuestionSubtitle } from "./QuestionControls";
import { type QuestionEditorProps, useQuestionDraft } from "./useQuestionDraft";
import { type NamedChartSpec, renameInChart, suggestChart } from "./visualization";

/** An answer that took longer is asked for only on request. In milliseconds. */
const slow = 4000;

/** The text of a definition with its parameters, which tells whether an answer is about it. Their labels change nothing. */
const textOf = (definition: Definition | undefined, parameters: readonly Parameter[]) =>
  definition === undefined ? "" : JSON.stringify([definition, parameters.map((parameter) => ({ ...parameter, label: "" }))]);

/** The workspace of a question that this person may build. Its answer follows what they change. */
export function BuilderQuestion(props: QuestionEditorProps) {
  const { user } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const editing = useQuestionDraft<BuilderDraft>(props, emptyBuilderDraft, toBuilderDraft);
  const { draft, change, changeConnection, connection, connections, title, onConnection, dialog, setDialog, saving, draftName } = editing;
  const { connectionId, definition, declarations } = draft;

  const [values, setValues] = useState<ParameterInput>({});
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  const [openPart, setOpenPart] = useState<string>();
  const [view, setView] = useState<ResultView>(draft.showAs);
  const { answer, start, cancel, reset } = useRun();
  const { exporting, start: startExport } = useExport();
  const schema = useSchema(connection?.id);
  const loadedAt = schema.catalog?.loaded_at;
  const used = useMemo(() => declarationsOf(draft), [draft]);
  const parameters = useMemo(() => parametersToSend(draft), [draft]);
  const compiling = useCompiled(connection?.id, definition, parameters, loadedAt);
  const choices = useChoices(connection?.id, definition, loadedAt);
  const compiled = compiling.data;
  const failure = compiling.error ?? choices.error;
  const text = textOf(definition, parameters);

  /** Whether changes ask the database at once. After a slow answer, or one that was cancelled, they wait for Run. */
  const [isDirect, setDirect] = useState(true);
  /** The definition that was sent last, so that each one is sent only once without being asked. */
  const sent = useRef<string>(undefined);
  /** Since when queries run without an answer. A change replaces the one before it. */
  const busySince = useRef(0);
  // Leaving cancels what was sent, so coming back sends it again.
  useEffect(() => () => { sent.current = undefined; }, []);

  const requestFor = (action: "run" | "export", resolved: Asked["values"]): RunRequest => ({
    path: `/api/connections/${connectionId}/builder/${action}`,
    body: { definition, parameters, values: resolved },
  });
  // What happens later acts on what the screen has then: an answer arrives, or a key first
  // completes what is typed.
  const latest = useRef<Record<"runAgain" | "save" | "readTables", () => void>>(undefined);
  const run = (resolved: Asked["values"]) => {
    sent.current = `${connectionId} ${text}`;
    if (answer.execution.state !== "running") {
      busySince.current = performance.now();
    }
    if (draft.isMoved === true) {
      change({ isMoved: undefined });
    }
    void start(requestFor("run", resolved), { connectionId, query: text, values: resolved }).then((outcome) => {
      if (outcome?.state === "failed" && outcome.error.code === "invalid_definition") {
        // The database changed since this page read its tables. With the new ones, the problem gets its place.
        latest.current?.readTables();
      }
      if (outcome !== undefined) {
        setDirect(outcome.state !== "cancelled" && (outcome.duration ?? 0) < slow);
      }
    });
  };

  // A saved question shows its answer at once. Everything else is sent when it is known to work.
  const isReady = compiling.isCurrent && compiled?.sql != null;
  const isFirst = answer.about === undefined && !editing.wasRestored && editing.saved !== undefined && !editing.changed;
  const shouldRun = definition !== undefined && connection !== undefined && draft.isMoved !== true && (isFirst || (isReady && isDirect));
  useEffect(() => {
    if (!shouldRun || sent.current === `${connectionId} ${text}`) {
      return;
    }
    if (answer.execution.state === "running" && answer.about?.connectionId === connectionId && performance.now() - busySince.current >= slow) {
      return; // Its end tells whether changes go on asking at once. Starting anew each time would only keep the database busy.
    }
    const resolved = resolveParameters(used, values);
    if (resolved.ok) {
      run(resolved.values);
    } else {
      // The person is still entering a value, so they also say when it is complete.
      sent.current = `${connectionId} ${text}`;
    }
  });

  // The name of a column follows what it is, and the chart that somebody chose follows the name.
  // The draft has both, because the page can be left before the new names are known.
  const { columnNames: named } = draft;
  if (compiling.isCurrent && compiled !== undefined && compiled.sql !== null && JSON.stringify(named) !== JSON.stringify(compiled.columns)) {
    change({ columnNames: compiled.columns, chart: draft.chart && named ? renameInChart(draft.chart, named, compiled.columns) : draft.chart });
  }

  const { execution, outdated } = answerFor(answer, { connectionId, query: text, declarations: used, values });
  const result = resultOf(execution);
  const suggestion: NamedChartSpec | undefined = result && suggestChart(result.columns);

  /** Calls `action` if the question works as far as it is known, otherwise says why not. */
  const whenWhole = (action: () => void) => {
    if (definition === undefined) {
      toast("error", "Choose a table first.");
    } else if (compiling.isCurrent && compiled?.sql === null) {
      toast("error", `The question is not complete. ${compiled.problems[0]?.message ?? ""}`);
    } else {
      action();
    }
  };
  /** The same, with the values of the parameters. */
  const whenComplete = (action: (resolved: Asked["values"]) => void) => {
    onConnection(() => {
      whenWhole(() => {
        const resolved = resolveParameters(used, values);
        setProblems(resolved.ok ? undefined : resolved.problems);
        if (resolved.ok) {
          action(resolved.values);
        }
      });
    });
  };
  const runAgain = () => { whenComplete(run); };
  // The chart gets the new names of columns from the check of the definition, so saving waits for it.
  const [wantsSave, setWantsSave] = useState(false);
  const unchecked = compiling.error === undefined ? (schema.catalog === undefined ? schema.error : undefined) : describeError(compiling.error);
  const isChecking = definition !== undefined && connection !== undefined && !compiling.isCurrent && unchecked === undefined;
  const save = () => {
    if (isChecking) {
      setWantsSave(true);
    } else if (definition !== undefined && connection !== undefined && unchecked !== undefined) {
      toast("error", `The question was not saved, because it could not be checked. ${unchecked}`);
    } else {
      whenWhole(editing.save);
    }
  };

  /** Shows a version without what this person changed. */
  function show(newest: Question) {
    editing.load(newest);
    setView(toBuilderDraft(newest).showAs);
    reset();
    sent.current = undefined;
    setOpenPart(undefined);
    setValues({});
    setProblems(undefined);
  }

  useLayoutEffect(() => { latest.current = { runAgain, save, readTables: schema.onRefresh }; });
  useEffect(() => {
    if (!wantsSave || isChecking) {
      return undefined;
    }
    const timer = window.setTimeout(() => {
      setWantsSave(false);
      latest.current?.save();
    });
    return () => { window.clearTimeout(timer); };
  }, [wantsSave, isChecking]);

  const mayWriteSql = connection !== undefined && canEdit("sql", connection.access);
  const continueInSql = (sql: string, on: string, settings: Partial<SqlDraft>) => {
    // Nothing that was continued before and not saved is lost.
    let name = convertedDraftName(draftName);
    while (readDraft(user.id, name) !== null) {
      name += "+";
    }
    writeDraft(user.id, name, { ...emptyDraft, connectionId: on, ...settings, sql, isJustMade: true } satisfies SqlDraft);
    void navigate(`${newQuestionPath("sql", on)}&draft=${encodeURIComponent(name)}`);
  };

  const isWaiting = !isDirect && isReady && outdated === "query" && execution.state !== "running";
  return (
    <div
      style={{ display: "contents" }}
      onKeyDown={(event: KeyboardEvent) => {
        // The same as in the SQL editor.
        if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && dialog === undefined) {
          if (event.key === "Enter" && execution.state !== "running") {
            event.preventDefault();
            latest.current?.runAgain();
          } else if (event.key === "s") {
            event.preventDefault();
            if (!saving) {
              latest.current?.save();
            }
          }
        }
      }}
    >
      <QuestionWorkspace
        title={title}
        subtitle={<QuestionSubtitle editing={editing} onChange={changeConnection} />}
        browserKind="builder"
        browserFirst={definition === undefined}
        browser={(done) => (
          <BuilderPanel
            connectionId={connectionId}
            schema={schema}
            definition={definition}
            onChange={(next) => { change({ definition: next }); }}
            declarations={declarations}
            onDeclarationsChange={(next) => {
              setProblems(undefined);
              change({ declarations: next });
            }}
            choices={choices.data}
            compiled={compiled}
            fits={compiling.fits}
            areChoicesCurrent={choices.isCurrent}
            failure={
              failure && {
                error: failure,
                onRetry: () => {
                  compiling.retry();
                  choices.retry();
                },
              }
            }
            note={isWaiting ? "The last answer took a while, so changes wait until you press Run." : undefined}
            open={openPart}
            onOpen={setOpenPart}
            onDone={done}
          />
        )}
        execution={execution}
        outdated={outdated}
        idle={
          definition === undefined ? (
            <EmptyState title="Ask a question">Choose a table. Its rows appear here, and then you can filter and summarize them.</EmptyState>
          ) : (
            <EmptyState title="No answer yet">
              {compiled?.sql === null ? "The question has a problem. It is marked where it is." : "Press Run to see the answer."}
            </EmptyState>
          )
        }
        onRun={runAgain}
        onCancel={cancel}
        onSave={save}
        saving={saving || wantsSave}
        view={view}
        onViewChange={setView}
        chart={(rows) => (
          <ChartPane result={rows} label={title} chart={draft.chart} onChange={(chart) => { change({ chart, showAs: "chart" }); }} />
        )}
        sql={
          definition === undefined ? undefined : (
            <SqlPreview
              sql={compiled?.sql ?? undefined}
              isCurrent={compiling.isCurrent}
              hasParameters={parametersOf(definition).size > 0}
              onContinue={
                mayWriteSql && compiling.isCurrent && compiled?.sql != null
                  ? () => {
                      continueInSql(compiled.sql ?? "", connectionId, {
                        // SQL cannot leave out a filter, so an answer without a value would be another one.
                        declarations: used.map((declaration) => ({ ...declaration, required: true })),
                        name: draft.name === "" ? "" : `${draft.name} (SQL)`,
                        description: draft.description,
                        showAs: draft.showAs,
                        chart: draft.chart,
                      });
                    }
                  : undefined
              }
            />
          )
        }
        parameters={
          used.length === 0 ? undefined : (
            <ParameterInputs
              parameters={used}
              values={values}
              problems={problems}
              onChange={(next) => {
                setProblems(undefined);
                setValues(next);
              }}
              onSubmit={runAgain}
            />
          )
        }
        changed={editing.changed}
        actions={
          <QuestionMenu editing={editing}>
            {definition !== undefined && <MenuItem onSelect={() => { setView("sql"); }}>Show the SQL</MenuItem>}
            <MenuItem onSelect={() => { setDialog("history"); }}>Recent queries</MenuItem>
          </QuestionMenu>
        }
        resultActions={
          <Button
            variant="quiet"
            pending={exporting}
            onClick={() => { whenComplete((resolved) => { void startExport(requestFor("export", resolved)); }); }}
          >
            Export as CSV
          </Button>
        }
      />
      <QuestionDialogs editing={editing} view={view} suggestion={suggestion} onLoad={show} />
      <HistoryDialog
        open={dialog === "history"}
        onClose={() => { setDialog(undefined); }}
        onChoose={
          connections.some(({ access }) => canEdit("sql", access))
            ? ({ sql, kind, connectionId: ranOn, questionId }) => {
                setDialog(undefined);
                const known = connections.find(({ id, access }) => id === ranOn && canEdit("sql", access)) ?? connections.find(({ access }) => canEdit("sql", access));
                if (known !== undefined) {
                  continueInSql(sql, known.id, {
                    // Those of another question could have the same names and mean something else.
                    declarations: declarationsForPast(sql, kind, questionId === undefined || questionId === editing.saved?.id ? declarations : []),
                  });
                }
              }
            : undefined
        }
        explanation="Choosing one opens its SQL as a new question."
      />
    </div>
  );
}
