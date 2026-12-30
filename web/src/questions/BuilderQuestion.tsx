import { type KeyboardEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import type { Parameter, Question } from "../api/types";
import { usePageNavigate } from "../app/late";
import { BuilderPanel } from "../builder/BuilderPanel";
import { isSortable } from "../builder/choices";
import {
  asAsked,
  type Column,
  columnNames,
  type Definition,
  filtersAlike,
  fromSent,
  isUnfinished,
  missingIn,
  namesBesides,
  parametersOf,
  placedIn,
  rowKindOf,
  sortFirst,
  tablesOf,
  waitsAgain,
  withLists,
  withSource,
} from "../builder/definition";
import { SqlPreview } from "../builder/SqlPreview";
import { UnfinishedFilters } from "../builder/UnfinishedFilters";
import { useChoices, useCompiled } from "../builder/useBuilder";
import { itemOf, partName } from "../builder/words";
import { canEdit, newQuestionPath } from "../connections/access";
import { useSchema } from "../connections/useSchema";
import { summaryOfSent } from "../dashboards/values";
import { QuestionParts } from "../deeper/QuestionParts";
import type { AskedQuestion } from "../deeper/steps";
import { ParameterInputs } from "../editor/Parameters";
import { useSettling } from "../editor/settling";
import { SettlingContext } from "../editor/settlingContext";
import { WithEvents } from "../events/WithEvents";
import { listsOfDraft } from "../lists/load";
import { answerFor, type Asked } from "../runs/answer";
import type { ResultColumn } from "../results/resultSet";
import { exportAs, type FileFormat, type RunRequest, savedExport, savedRun } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { withinSentence } from "../schedules/words";
import { readDraft, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { type ParameterInput, resolveParameters } from "../sql/parameters";
import { Button, EmptyState, MenuItem, useToast } from "../ui";
import { resultOf } from "../workspace/execution";
import { QuestionWorkspace, type ResultView } from "../workspace/QuestionWorkspace";
import { ChartPane } from "./ChartPane";
import { useFittingView } from "./useFittingView";
import { useGivenValues } from "./useGivenValues";
import {
  type BuilderDraft,
  convertedDraftName,
  declarationsForPast,
  declarationsOf,
  emptyBuilderDraft,
  emptyDraft,
  eventsFolderOf,
  parametersToSend,
  withoutLists,
  redefine,
  type SqlDraft,
  toBuilderDraft,
} from "./draft";
import { FigureNotice } from "./FigureNotice";
import { HistoryDialog } from "./HistoryDialog";
import { noticeOf, QuestionDialogs, QuestionMenu, QuestionSubtitle } from "./QuestionControls";
import { ResultButtons } from "./ResultButtons";
import { TablePane } from "./TablePane";
import { followTable, toSent } from "./tableColumns";
import { type QuestionEditorProps, useQuestionDraft } from "./useQuestionDraft";
import { followColumns, hasColumnsOf, isWhole, type NamedChartSpec, suggestChart } from "./visualization";

/** An answer that took longer is asked for only on request. In milliseconds. */
const slow = 4000;

/** The text of a definition with its parameters, which tells whether an answer is about it. Their labels change nothing. */
const textOf = (definition: Definition | undefined, parameters: readonly Parameter[]) =>
  definition === undefined
    ? ""
    : JSON.stringify([definition, parameters.map((parameter) => ({ ...parameter, label: "" }))]);

const capitalized = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

const noColumns: readonly Column[] = [];

/** The definition whose text this is. */
const definitionIn = (text: string) => (text === "" ? undefined : (JSON.parse(text) as [Definition])[0]);

/** The workspace of a question that this person may build. Its answer follows what they change. */
export function BuilderQuestion(props: QuestionEditorProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const editing = useQuestionDraft<BuilderDraft>(props, emptyBuilderDraft, toBuilderDraft);
  const {
    draft,
    change,
    changeConnection,
    connection,
    connections,
    title,
    onConnection,
    dialog,
    setDialog,
    saving,
    draftName,
  } = editing;
  const { connectionId, definition, declarations } = draft;

  const [values, setValues] = useState<ParameterInput>(useGivenValues(props.question));
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  const [openPart, setOpenPart] = useState<string>();
  const [view, setView] = useState<ResultView>(draft.showAs);
  /** Whether the settings of the table are open. */
  const [arranging, setArranging] = useState(false);
  const [calls, setCalls] = useState(0);
  const { answer, start, cancel, reset } = useRun();
  const { exporting, start: startExport } = useExport();
  const schema = useSchema(connection?.id);
  const loadedAt = schema.catalog?.loaded_at;
  const used = useMemo(() => declarationsOf(draft), [draft]);
  const parameters = useMemo(() => withoutLists(parametersToSend(draft)), [draft]);
  /** What is asked: a filter without a value does nothing yet. */
  const whole = useMemo(() => definition && asAsked(definition), [definition]);
  const compiling = useCompiled(connection?.id, whole, parameters, loadedAt, editing.saved?.id, draft.startsFrom);
  const choices = useChoices(connection?.id, definition, loadedAt, editing.saved?.id, draft.startsFrom);
  const { data } = compiling;
  const compiled = useMemo(
    () =>
      data &&
      definition && {
        ...data,
        problems: placedIn(data.problems, definition),
        warnings: placedIn(data.warnings, definition),
      },
    [data, definition],
  );
  const failure = compiling.error ?? choices.error;
  const text = textOf(whole, parameters);

  /** Whether changes ask the database at once. After a slow answer, or one that was cancelled, they wait for Run. */
  const [isDirect, setDirect] = useState(true);
  /** The definition that was sent last, so that each one is sent only once without being asked. */
  const sent = useRef<string>(undefined);
  /** Since when queries run without an answer. A change replaces the one before it. */
  const busySince = useRef(0);
  // Leaving cancels what was sent, so coming back sends it again.
  useEffect(
    () => () => {
      sent.current = undefined;
    },
    [],
  );

  const requestFor = (action: "run" | "export", resolved: Asked["values"]): RunRequest => ({
    path: `/api/connections/${connectionId}/builder/${action}`,
    // The server decides whether this still is that question, for the history.
    body: {
      definition: whole,
      parameters,
      values: resolved,
      ...(editing.saved === undefined ? {} : { question_id: editing.saved.id }),
      ...(draft.startsFrom === undefined ? {} : { starts_from: draft.startsFrom }),
    },
  });
  const settling = useSettling();
  // What happens later acts on what the screen has then: an answer arrives, or what is typed first
  // becomes a value.
  const latest = useRef<
    Record<"save" | "readTables", () => void> &
      Record<"run" | "follow", (counted: ParameterInput | undefined) => void> & { exportRows: typeof exportRows }
  >(undefined);
  const run = (resolved: Asked["values"], { stored }: { stored: boolean } = { stored: false }) => {
    sent.current = `${connectionId} ${text}`;
    if (answer.execution.state !== "running") {
      busySince.current = performance.now();
    }
    if (draft.isMoved === true) {
      change({ isMoved: undefined });
    }
    // Then the result is that of the saved question, and stored for everyone.
    const saved = editing.changed ? undefined : editing.saved;
    void start(
      saved?.scheduled === true
        ? { ...savedRun(saved, resolved, { stored }), questionVersion: saved.version }
        : requestFor("run", resolved),
      { connectionId, query: text, values: resolved },
    ).then((outcome) => {
      if (outcome?.state === "failed" && outcome.error.code === "invalid_definition") {
        // The database changed since this page read its tables. With the new ones, the problem gets its place.
        latest.current?.readTables();
      }
      if (outcome !== undefined) {
        setDirect(outcome.state !== "cancelled" && (outcome.duration ?? 0) < slow);
      }
    });
  };

  // What the answer is about, also while it is awaited. For a scheduled question that is a version.
  const askedAbout = answer.about?.query;
  const asked = useMemo(
    () =>
      typeof askedAbout === "string"
        ? definitionIn(askedAbout)
        : askedAbout !== undefined && editing.saved?.definition
          ? fromSent(editing.saved.definition)
          : undefined,
    [askedAbout, editing.saved],
  );
  const rowKind = rowKindOf(asked);
  /** The last definition whose filters were those of the rows. It also has the ones that waited for a value then. */
  const [applied, setApplied] = useState(definition);
  if (applied !== definition && definition !== undefined && asked !== undefined && filtersAlike(definition, asked)) {
    setApplied(definition);
  }
  const isHeld =
    definition !== undefined &&
    asked !== undefined &&
    waitsAgain(definition, applied !== undefined && filtersAlike(applied, asked) ? applied : asked);

  // A saved question shows its answer at once. Everything else is sent when it is known to work.
  const isReady = compiling.isCurrent && compiled?.sql != null;
  const isFirst = answer.about === undefined && !editing.wasRestored && editing.saved !== undefined && !editing.changed;
  const shouldRun =
    definition !== undefined &&
    connection !== undefined &&
    draft.isMoved !== true &&
    !isHeld &&
    (isFirst || (isReady && isDirect));
  useEffect(() => {
    if (!shouldRun || sent.current === `${connectionId} ${text}`) {
      return;
    }
    if (
      answer.execution.state === "running" &&
      answer.about?.connectionId === connectionId &&
      performance.now() - busySince.current >= slow
    ) {
      return; // Its end tells whether changes go on asking at once. Starting anew each time would only keep the database busy.
    }
    sent.current = `${connectionId} ${text}`;
    settling.settle("follow", (counted) => {
      latest.current?.follow(counted);
    });
  });
  /** Runs what changed, unless the person is still entering a value: then they also say when it is complete. */
  const follow = (counted: ParameterInput | undefined) => {
    if (!shouldRun) {
      return; // Something else changed while the values were checked.
    }
    const resolved = resolveParameters(used, counted ?? values);
    if (resolved.ok) {
      run(resolved.values, { stored: true });
    }
  };

  const { execution, outdated } = answerFor(answer, { connectionId, query: text, declarations: used, values });
  /** Of the rows on the screen, unless something changed since. */
  const stored = outdated === undefined ? answer.stored : undefined;
  const result = resultOf(execution);
  // The rows can be those of an earlier definition, whose columns had other names. The chart
  // of the draft has the names of now, so it goes through the changes in between.
  const columns = definition?.columns ?? noColumns;
  const about = answer.about?.query;
  const [since, setSince] = useState<{ about: typeof about; steps: readonly (readonly Column[])[] }>({
    about,
    steps: [columns],
  });
  if (since.about !== about || since.steps.at(-1) !== columns) {
    const shown = typeof about === "string" ? (definitionIn(about)?.columns ?? noColumns) : columns;
    const before = since.about === about ? since.steps : [shown];
    // Nothing is in between if the columns are those of the rows again, however that came about.
    setSince({ about, steps: JSON.stringify(shown) === JSON.stringify(columns) ? [columns] : [...before, columns] });
  }
  const besides = namesBesides(definition);
  const [toShown, toDraft, tableToShown, tableToDraft] = useMemo(() => {
    const through =
      <T,>(
        steps: typeof since.steps,
        follow: (now: T, before: readonly Column[], after: readonly Column[], taken: readonly string[]) => T,
      ) =>
      (chart: T) =>
        steps.reduce((now, step, index) => follow(now, steps[index - 1] ?? step, step, besides), chart);
    const back = since.steps.toReversed();
    return [
      through<NamedChartSpec | undefined>(back, followColumns),
      through<NamedChartSpec | undefined>(since.steps, followColumns),
      through(back, followTable),
      through(since.steps, followTable),
    ];
  }, [since, besides]);
  const shownTable = useMemo(() => tableToShown(draft.columns), [tableToShown, draft.columns]);
  const shownChart = useMemo(() => toShown(draft.chart), [toShown, draft.chart]);
  useFittingView(execution, shownChart, view, setView);
  const suggested = toDraft(result && suggestChart(result, rowKind));
  const suggestion = suggested && isWhole(suggested) ? suggested : undefined;

  /** There while the panel has to move the focus to the open part. */
  const [wanted, setWanted] = useState<object>();
  const forgetWanted = useCallback(() => {
    setWanted(undefined);
  }, []);
  const goTo = (part: string) => {
    const item = itemOf(part);
    if (item !== undefined) {
      setOpenPart(item);
      setWanted({});
    }
  };
  /** Moves the focus to where the first calculation is added. */
  const goToSummaries = () => {
    setOpenPart("summaries");
    setWanted({});
  };
  const problem = compiling.isCurrent && compiled?.sql === null ? compiled.problems[0] : undefined;
  /** Such as "The filter on total: The value must be a number." */
  const explained =
    definition && problem && `${capitalized(partName(problem.part, definition))}: ${withinSentence(problem.message)}`;
  /** Calls `action` if the question works as far as it is known, otherwise says why not. */
  const whenWhole = (action: () => void) => {
    if (definition === undefined) {
      toast("error", "Choose a table first.");
    } else if (problem !== undefined) {
      toast("error", `The question does not work yet. ${explained ?? ""}`);
      goTo(problem.part);
    } else {
      action();
    }
  };
  /** The same, with the values of the parameters. */
  const whenComplete = (counted: ParameterInput | undefined, action: (resolved: Asked["values"]) => void) => {
    onConnection(() => {
      whenWhole(() => {
        const resolved = resolveParameters(used, counted ?? values);
        setProblems(resolved.ok ? undefined : resolved.problems);
        if (resolved.ok) {
          action(resolved.values);
        }
      });
    });
  };
  const runAgain = () => {
    settling.settle("run", (counted) => {
      latest.current?.run(counted);
    });
  };
  /** Calls `action`, unless a filter has no value: what leaves this page must not lose it without a word. */
  const whenFiltered = (what: string, action: () => void) => {
    const at = definition?.filters.findIndex(isUnfinished) ?? -1;
    const filter = definition?.filters[at];
    if (definition !== undefined && filter !== undefined) {
      const part = `filters[${String(at)}]`;
      toast(
        "error",
        `Enter ${missingIn(filter)} for ${partName(part, definition)}, or remove it. Then you can ${what}.`,
      );
      goTo(part);
    } else {
      action();
    }
  };
  // The server checks the definition once more, so this does not wait for what it says now.
  const save = () => {
    settling.settle("save", () => {
      latest.current?.save();
    });
  };
  const exportRows = (counted: ParameterInput | undefined, format: FileFormat) => {
    whenFiltered("export the rows", () => {
      whenComplete(counted, (resolved) => {
        const request =
          editing.saved !== undefined && stored !== undefined
            ? savedExport(editing.saved, resolved, stored)
            : requestFor("export", resolved);
        void startExport(exportAs(request, format, toSent(draft.columns)));
      });
    });
  };

  /** Forgets the answer and what was entered for it. The next question can mean something else by the same names. */
  function forget() {
    reset();
    sent.current = undefined;
    setOpenPart(undefined);
    setValues({});
    setProblems(undefined);
  }

  /** Shows a version without what this person changed. */
  function show(newest: Question) {
    editing.load(newest);
    setView(toBuilderDraft(newest).showAs);
    forget();
  }

  useLayoutEffect(() => {
    latest.current = {
      save: () => {
        whenFiltered("save the question", () => {
          whenWhole(editing.save);
        });
      },
      run: (counted) => {
        whenComplete(counted, (resolved) => {
          run(resolved);
        });
      },
      follow,
      exportRows,
      readTables: schema.onRefresh,
    };
  });

  const mayWriteSql = connection !== undefined && canEdit("sql", connection.access);
  const continueInSql = (sql: string, on: string, settings: Partial<SqlDraft>) => {
    // Nothing that was continued before and not saved is lost.
    let name = convertedDraftName(draftName);
    while (readDraft(user.id, name) !== null) {
      name += "+";
    }
    writeDraft(user.id, name, {
      ...emptyDraft,
      connectionId: on,
      ...settings,
      sql,
      isJustMade: true,
    } satisfies SqlDraft);
    void navigate(`${newQuestionPath("sql", on)}&draft=${encodeURIComponent(name)}`);
  };

  // The rows have to be those of the question on the screen, so that a name stands for the same column.
  const onSort =
    definition === undefined || outdated !== undefined
      ? undefined
      : ({ name }: ResultColumn, descending: boolean) => {
          const column = columnNames(definition.columns).indexOf(name);
          if (column >= 0) {
            change(redefine(draft, sortFirst(definition, column, descending)));
          }
        };
  const canSort = ({ name }: ResultColumn) => {
    const column = definition?.columns[columnNames(columns).indexOf(name)];
    return (
      definition !== undefined &&
      definition.box === undefined &&
      definition.histogram === undefined &&
      column !== undefined &&
      isSortable(
        choices.data,
        tablesOf(withLists(withSource(schema.catalog, choices.data?.source), choices.data?.lists), definition),
        column,
      )
    );
  };

  /** What the rows on the screen are about, so that somebody can go on from a part of them. */
  const parts = useMemo<AskedQuestion | undefined>(
    () =>
      outdated !== undefined || asked === undefined || asked.cohort !== undefined || connection === undefined
        ? undefined
        : {
            startsFrom: editing.saved?.id ?? draft.startsFrom,
            eventsFrom: eventsFolderOf(draft, editing.saved),
            connectionId,
            definition: asked,
            parameters: parametersToSend(draft),
            values: answer.about?.values ?? {},
            periods: answer.periods,
            storedAt: answer.stored?.at,
            chart: draft.chart,
            columns: draft.columns,
          },
    [outdated, asked, connection, connectionId, draft, answer, editing.saved],
  );
  const isWaiting = !isDirect && isReady && outdated === "query" && execution.state !== "running";
  return (
    <SettlingContext value={settling.context}>
      <div
        style={{ display: "contents" }}
        onKeyDown={(event: KeyboardEvent) => {
          // The same as in the SQL editor. The workspace has the key that runs it.
          if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && dialog === undefined) {
            if (event.key === "s") {
              event.preventDefault();
              if (saving) {
                toast("error", "An earlier save is still running. Save again when it has finished.");
              } else {
                save();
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
          browserWanted={wanted}
          browser={(done) => (
            <BuilderPanel
              connectionId={connectionId}
              questionId={editing.saved?.id}
              schema={schema}
              definition={definition}
              onChange={(next) => {
                const changes = redefine(draft, next);
                change(changes);
                if (changes.showAs !== draft.showAs) {
                  setView(changes.showAs);
                }
              }}
              declarations={declarations}
              onDeclarationsChange={(next) => {
                setProblems(undefined);
                change({ declarations: next });
              }}
              choices={choices.data}
              compiled={compiled}
              fits={compiling.fits}
              areChoicesCurrent={choices.isCurrent}
              isAnswered={execution.state === "succeeded" && outdated === undefined}
              failure={
                failure && {
                  error: failure,
                  onRetry: () => {
                    compiling.retry();
                    choices.retry();
                  },
                }
              }
              note={isWaiting ? "The last query took a while, so changes do not run until you press Run." : undefined}
              open={openPart}
              onOpen={setOpenPart}
              wanted={wanted}
              onFollowed={forgetWanted}
              onDone={done}
            />
          )}
          notice={noticeOf(editing, stored)}
          runLabel={editing.saved?.scheduled === true && !editing.changed ? "Run now" : "Run"}
          execution={execution}
          stored={stored}
          outdated={outdated}
          rowLimit={{
            onOpen: () => {
              goTo("row_limit");
            },
          }}
          given={summaryOfSent(used, answer.about?.values)}
          explanation={
            definition !== undefined && (
              <>
                <UnfinishedFilters
                  definition={definition}
                  isHeld={isHeld}
                  hasRows={result !== undefined || execution.state === "running"}
                  onGoTo={goTo}
                />
                {(draft.showAs === "chart" || view === "chart") && (
                  <FigureNotice
                    result={result}
                    chart={shownChart}
                    onChange={(chart) => {
                      change({ chart: toDraft(chart), showAs: "chart" });
                      setView("chart");
                    }}
                    onNewestFirst={
                      onSort &&
                      ((column) => {
                        onSort(column, true);
                      })
                    }
                    canSort={canSort}
                  />
                )}
              </>
            )
          }
          idle={
            definition === undefined ? (
              <EmptyState title="Ask a question">
                Choose a table. Its rows appear here, and then you can filter and summarize them.
              </EmptyState>
            ) : (
              <EmptyState
                title="No result yet"
                action={
                  problem === undefined || itemOf(problem.part) === undefined ? undefined : (
                    <Button
                      onClick={() => {
                        goTo(problem.part);
                      }}
                    >
                      Go to it
                    </Button>
                  )
                }
              >
                {explained ?? "Press Run to see the result."}
              </EmptyState>
            )
          }
          onRun={runAgain}
          onCancel={cancel}
          onSave={save}
          saving={saving}
          view={view}
          calls={calls}
          onViewChange={setView}
          keepsChart={(rows) => shownChart === undefined || hasColumnsOf(rows, shownChart)}
          table={(rows) => (
            <QuestionParts asked={parts}>
              <TablePane
                result={rows}
                label={`Result of ${title}`}
                settings={shownTable}
                open={arranging}
                onChange={(columns) => {
                  change({ columns: tableToDraft(columns) });
                }}
                onSort={onSort}
                canSort={canSort}
              />
            </QuestionParts>
          )}
          chart={(rows) => (
            <QuestionParts asked={parts}>
              <WithEvents folderId={eventsFolderOf(draft, editing.saved)}>
                <ChartPane
                  result={rows}
                  label={title}
                  chart={shownChart}
                  columns={shownTable}
                  rows={rowKind}
                  onSummarize={goToSummaries}
                  onChange={(chart) => {
                    change({ chart: toDraft(chart), showAs: "chart" });
                  }}
                />
              </WithEvents>
            </QuestionParts>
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
                        whenFiltered("continue in SQL", () => {
                          continueInSql(compiled.sql ?? "", connectionId, {
                            // SQL cannot leave out a filter, so an answer without a value would be another one.
                            declarations: used.map((declaration) => ({ ...declaration, required: true })),
                            eventsFrom: eventsFolderOf(draft, editing.saved),
                            name: draft.name === "" ? "" : `${draft.name} (SQL)`,
                            description: draft.description,
                            showAs: draft.showAs,
                            chart: draft.chart,
                            columns: draft.columns,
                          });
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
                loadList={listsOfDraft(api, connectionId, parametersToSend(draft))}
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
            <QuestionMenu editing={editing} onStartAgain={forget}>
              {definition !== undefined && (
                <MenuItem
                  onSelect={() => {
                    setView("sql");
                    setCalls(calls + 1);
                  }}
                >
                  Show the SQL
                </MenuItem>
              )}
              <MenuItem
                onSelect={() => {
                  setDialog("history");
                }}
              >
                Recent queries
              </MenuItem>
            </QuestionMenu>
          }
          resultActions={
            <ResultButtons
              exporting={exporting}
              onExport={(format) => {
                settling.settle("export", (counted) => {
                  latest.current?.exportRows(counted, format);
                });
              }}
              columns={{
                open: arranging,
                onOpen: (open) => {
                  setArranging(open);
                  setView("table");
                },
              }}
            />
          }
        />
        <QuestionDialogs
          editing={editing}
          view={view}
          suggestion={suggestion}
          result={result}
          onLoad={show}
          onScheduled={() => {
            if (!editing.changed) {
              // The effect above asks again, for a result that is stored.
              forget();
            }
          }}
        />
        <HistoryDialog
          open={dialog === "history"}
          onClose={() => {
            setDialog(undefined);
          }}
          onChoose={
            connections.some(({ access }) => canEdit("sql", access))
              ? ({ sql, kind, connectionId: ranOn, questionId }) => {
                  setDialog(undefined);
                  const known =
                    connections.find(({ id, access }) => id === ranOn && canEdit("sql", access)) ??
                    connections.find(({ access }) => canEdit("sql", access));
                  if (known !== undefined) {
                    continueInSql(sql, known.id, {
                      // Those of another question could have the same names and mean something else.
                      declarations: declarationsForPast(
                        sql,
                        kind,
                        questionId === undefined || questionId === editing.saved?.id ? declarations : [],
                      ),
                    });
                  }
                }
              : undefined
          }
          explanation="Choosing one opens its SQL as a new question."
        />
      </div>
    </SettlingContext>
  );
}
