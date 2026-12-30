import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import type { Question } from "../api/types";
import { summaryOfSent } from "../dashboards/values";
import { useColumnValues } from "../connections/useColumnValues";
import { useSchema } from "../connections/useSchema";
import { inDemo } from "../demo";
import { useSettling } from "../editor/settling";
import { useCatalogWithLists } from "../pasted/usePastedLists";
import { ListSettings } from "../lists/ListSettings";
import { listsOfDraft } from "../lists/load";
import { type Answer, answerFor, type Asked, outdatedBy } from "../runs/answer";
import { exportAs, type FileFormat, type RunRequest, savedExport, savedRun } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { useTablePreview } from "../schema/TablePreview";
import { useSession } from "../session/session";
import { declarationsFor, type ParameterInput, resolveParameters } from "../sql/parameters";
import { Button, useToast } from "../ui";
import { resultOf } from "../workspace/execution";
import type { ResultView } from "../workspace/QuestionWorkspace";
import { type SqlRequest, SqlWorkspace } from "../workspace/SqlWorkspace";
import { ChartPane } from "./ChartPane";
import {
  declarationsForPast,
  emptyDraft,
  eventsFolderOf,
  type SqlDraft,
  toParameters,
  toSqlDraft,
  withoutLists,
} from "./draft";
import { explainSql, readExplain } from "./explain";
import { FigureNotice } from "./FigureNotice";
import { HistoryDialog } from "./HistoryDialog";
import { MissingValues } from "../editor/MissingValues";
import { WithEvents } from "../events/WithEvents";
import { noticeOf, QuestionDialogs, QuestionMenu, QuestionSubtitle } from "./QuestionControls";
import { ResultButtons } from "./ResultButtons";
import { TablePane } from "./TablePane";
import { toSent } from "./tableColumns";
import { type QuestionEditorProps, useQuestionDraft } from "./useQuestionDraft";
import { useFittingView } from "./useFittingView";
import { useGivenValues } from "./useGivenValues";
import { hasColumnsOf, rowKindOfSql, suggestChart } from "./visualization";

/** The workspace of a question whose SQL this person may write. */
export function SqlQuestion(props: QuestionEditorProps) {
  const { question } = props;
  const { api, user } = useSession();
  const toast = useToast();
  const editing = useQuestionDraft(props, emptyDraft, toSqlDraft);
  const {
    saved,
    draft,
    change,
    changeConnection,
    changed,
    connection,
    connections,
    title,
    onConnection,
    dialog,
    setDialog,
    saving,
  } = editing;

  const given = useGivenValues(question);
  const [values, setValues] = useState<ParameterInput>(given);
  const [view, setView] = useState<ResultView>(draft.showAs);
  /** Whether the settings of the table are open. */
  const [arranging, setArranging] = useState(false);
  const [plan, setPlan] = useState<{ plan: unknown; about: Asked }>();
  const { answer, start, cancel, reset } = useRun();
  const { exporting, start: startExport } = useExport();
  const schema = useSchema(connection?.id);
  const loadValues = useColumnValues(connection?.id, schema.catalog);
  const catalog = useCatalogWithLists(schema.catalog, connection?.id);
  const { preview, onPreview } = useTablePreview(connection?.id);

  const requestFor = (action: "run" | "export", { sql, values }: SqlRequest, sent = sql): RunRequest => ({
    path: `/api/connections/${draft.connectionId}/${action}`,
    // The server decides whether this still is that question, for the history.
    body: {
      sql: sent,
      parameters: withoutLists(toParameters(sql, draft.declarations)),
      values,
      ...(saved === undefined ? {} : { question_id: saved.id }),
    },
  });

  // A saved question shows its answer at once. Unsaved SQL waits for its author.
  const [answering, setAnswering] = useState(
    editing.wasRestored || question === undefined ? undefined : { question, given },
  );
  const first = useMemo(() => {
    if (answering?.question.sql === undefined) {
      return undefined;
    }
    const { question, given } = answering;
    const { sql = "", connection } = question;
    const { declarations } = toSqlDraft(question);
    const resolved = resolveParameters(declarationsFor(sql, declarations), given);
    if (!resolved.ok) {
      return undefined;
    }
    const { values } = resolved;
    const about = { connectionId: connection.id, query: sql, sql, values };
    if (question.scheduled === true) {
      return { request: { ...savedRun(question, values, { stored: true }), questionVersion: question.version }, about };
    }
    return {
      request: {
        path: `/api/connections/${connection.id}/run`,
        body: { sql, parameters: withoutLists(toParameters(sql, declarations)), values, question_id: question.id },
      },
      about,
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
  const aboutOf = (request: SqlRequest): Asked => ({
    connectionId: draft.connectionId,
    query: draft.sql,
    sql: request.sql,
    values: request.values,
  });
  const { execution, outdated } = answerFor(answer, asking);
  const planOutdated = plan && outdatedBy(plan.about, asking);

  // The same functions each time, so that typing in the editor does not draw the result again.
  const arrange = useCallback(
    (columns: SqlDraft["columns"]) => {
      change({ columns });
    },
    [change],
  );
  const draw = useCallback(
    (chart: SqlDraft["chart"]) => {
      change({ chart, showAs: "chart" });
    },
    [change],
  );
  useFittingView(execution, draft.chart, view, setView);
  /** Of the rows on the screen, unless something changed since. */
  const stored = outdated === undefined ? answer.stored : undefined;
  /** Whether running this is running the saved question, whose result is stored for everyone. */
  const isSaved = ({ sql, from }: SqlRequest) =>
    saved?.scheduled === true && !changed && from === 0 && sql === saved.sql;

  const result = resultOf(execution);
  const rowKind = rowKindOfSql(answer.about?.sql);
  const suggestion = useMemo(() => result && suggestChart(result, rowKind), [result, rowKind]);

  /** Shows a version without what this person changed. */
  function show(newest: Question) {
    editing.load(newest);
    setPlan(undefined);
    setView(toSqlDraft(newest).showAs);
    // It runs with its defaults, unless it needs a value first.
    reset();
    setValues({});
    setAnswering({ question: newest, given: {} });
  }

  const settling = useSettling();
  const exportRows = (counted: ParameterInput | undefined, format: FileFormat) => {
    onConnection(() => {
      const resolved = resolveParameters(declarationsFor(draft.sql, draft.declarations), counted ?? values);
      if (resolved.ok) {
        const request =
          saved !== undefined && stored !== undefined
            ? savedExport(saved, resolved.values, stored)
            : requestFor("export", { sql: draft.sql, from: 0, values: resolved.values });
        void startExport(exportAs(request, format, toSent(draft.columns)));
      } else {
        toast("error", "Some parameters need a value first.");
      }
    });
  };
  // What is typed first becomes a value, and changes the page.
  const latest = useRef({ exportRows, save: editing.save });
  useLayoutEffect(() => {
    latest.current = { exportRows, save: editing.save };
  });

  return (
    <>
      <SqlWorkspace
        title={title}
        questionId={saved?.id}
        startWriting={question === undefined}
        subtitle={<QuestionSubtitle editing={editing} onChange={changeConnection} />}
        sql={draft.sql}
        onSqlChange={(sql) => {
          change({ sql });
        }}
        schema={{ ...schema, catalog, onPreview }}
        loadValues={loadValues}
        declarations={draft.declarations}
        onDeclarationsChange={(declarations) => {
          change({ declarations });
        }}
        values={values}
        onValuesChange={setValues}
        loadList={listsOfDraft(api, draft.connectionId, toParameters(draft.sql, draft.declarations))}
        list={(parameter, all, onChange) => (
          <ListSettings
            parameter={parameter}
            others={all.filter(({ name }) => name !== parameter.name)}
            connectionId={draft.connectionId}
            onChange={(choices) => {
              onChange({ ...parameter, choices });
            }}
          />
        )}
        execution={execution}
        stored={stored}
        outdated={outdated}
        given={summaryOfSent(asking.declarations, answer.about?.values)}
        onRun={(request) => {
          onConnection(() => {
            setPlan(undefined);
            if (view === "plan") {
              setView(draft.showAs);
            }
            const asked =
              saved !== undefined && isSaved(request)
                ? { ...savedRun(saved, request.values, { stored: false }), questionVersion: saved.version }
                : requestFor("run", request);
            void start(asked, aboutOf(request));
          });
        }}
        notice={noticeOf(editing, stored)}
        explanation={
          outdated === undefined && (
            <>
              {(draft.showAs === "chart" || view === "chart") && (
                <FigureNotice
                  isSql
                  result={result}
                  chart={draft.chart}
                  onChange={(chart) => {
                    change({ chart, showAs: "chart" });
                    setView("chart");
                  }}
                />
              )}
              <MissingValues
                declarations={asking.declarations}
                sql={draft.sql}
                values={answer.about?.values}
                result={result}
                onRequire={(name) => {
                  change({
                    declarations: asking.declarations.map((each) =>
                      each.name === name ? { ...each, required: true } : each,
                    ),
                  });
                }}
              />
            </>
          )
        }
        runLabel={saved?.scheduled === true && !changed ? "Run now" : "Run"}
        onCancel={cancel}
        onSave={() => {
          settling.settle("save", () => {
            latest.current.save();
          });
        }}
        settling={settling}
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
        keepsChart={(rows) => draft.chart === undefined || hasColumnsOf(rows, draft.chart)}
        table={(rows) => (
          <TablePane
            result={rows}
            label={`Result of ${title}`}
            settings={draft.columns}
            open={arranging}
            onChange={arrange}
          />
        )}
        chart={(rows) => (
          <WithEvents folderId={eventsFolderOf(draft, saved)}>
            <ChartPane
              result={rows}
              label={title}
              chart={draft.chart}
              columns={draft.columns}
              rows={rowKind}
              onChange={draw}
            />
          </WithEvents>
        )}
        changed={changed}
        actions={
          <QuestionMenu
            editing={editing}
            onStartAgain={() => {
              setValues({});
            }}
          />
        }
        tools={
          <Button
            variant="quiet"
            onClick={() => {
              setDialog("history");
            }}
          >
            Recent queries
          </Button>
        }
        offersHelp={connection?.sql_help === true && user.look === undefined && !inDemo}
        resultActions={
          <ResultButtons
            exporting={exporting}
            onExport={(format) => {
              settling.settle("export", (counted) => {
                latest.current.exportRows(counted, format);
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
        onScheduled={(question) => {
          if (!changed) {
            setValues({});
            setAnswering({ question, given: {} });
          }
        }}
      />
      {preview}
      <HistoryDialog
        open={dialog === "history"}
        onClose={() => {
          setDialog(undefined);
        }}
        onChoose={({ sql, kind, connectionId: ranOn }) => {
          setDialog(undefined);
          const known = connections.some(({ id }) => id === ranOn);
          const past = kind === "builder" ? { declarations: declarationsForPast(sql, kind, draft.declarations) } : {};
          change({ sql, ...past });
          if (known && ranOn !== undefined) {
            changeConnection(ranOn);
          }
        }}
        explanation={changed ? "Choosing one replaces the SQL in the editor, which is not saved." : undefined}
      />
    </>
  );
}
