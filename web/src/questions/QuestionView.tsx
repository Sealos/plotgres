import { type ReactNode, use, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { AlertsDialog, alertsPath } from "../alerts/AlertsDialog";
import { AlertStrip } from "../alerts/AlertStrip";
import type { QuestionAlerts } from "../alerts/types";
import type { Question, QuestionSchedule } from "../api/types";
import { useResource } from "../api/useResource";
import { MissingValues } from "../editor/MissingValues";
import { ParameterInputs } from "../editor/Parameters";
import { useSettling } from "../editor/settling";
import { SettlingContext } from "../editor/settlingContext";
import { AddToDashboard } from "../dashboards/AddToDashboard";
import { summaryOfSent } from "../dashboards/values";
import { WithEvents } from "../events/WithEvents";
import { listsOfQuestion } from "../lists/load";
import { useSession } from "../session/session";
import { answerFor, type Asked, outdatedBy } from "../runs/answer";
import { exportAs, type FileFormat, savedExport, savedRun } from "../runs/run";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { PrintContext } from "../print/context";
import { PrintItem } from "../print/PrintItem";
import { schedulePath } from "../schedules/ScheduleDialog";
import { ScheduleStrip } from "../schedules/ScheduleStrip";
import { type ParameterInput, resolveParameters } from "../sql/parameters";
import type { SentValue } from "../sql/several";
import { hintsFor } from "../sql/values";
import { Button, IconButton, Menu } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { resultOf } from "../workspace/execution";
import { QuestionWorkspace, type ResultView } from "../workspace/QuestionWorkspace";
import { ChartPane } from "./ChartPane";
import { toDeclaration } from "./declaration";
import { ResultButtons } from "./ResultButtons";
import { TablePane } from "./TablePane";
import { toSent } from "./tableColumns";
import { useFittingView } from "./useFittingView";
import { useGivenValues } from "./useGivenValues";
import { toAxis, toChartSpec } from "./visualization";

const parameterRefusals = new Set(["unknown_parameter", "parameter_required", "invalid_parameter_value"]);

/** The answer of a question, for people who may run it but not see or change its SQL. */
export function QuestionView({
  question,
  onNewer,
  notice,
}: {
  question: Question;
  /** Called when a newer version ran than this one, to load it. */
  onNewer: () => void;
  /** Above the answer. */
  notice?: ReactNode;
}) {
  usePageTitle(question.name);
  const { api, user } = useSession();
  const isLooking = user.look !== undefined;
  const { answer, start, cancel } = useRun();
  const { exporting, start: startExport } = useExport();
  const declarations = useMemo(() => question.parameters.map(toDeclaration), [question]);
  const given = useGivenValues(question);
  const [values, setValues] = useState<ParameterInput>(given);
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  const source = { connectionId: question.connection.id, query: question.version };
  /** The last run. The first one has the values of the address, and otherwise the defaults. */
  const [asked, setAsked] = useState<(Asked & { isFresh?: boolean }) | undefined>(() => {
    const first = resolveParameters(declarations, given);
    return first.ok ? { ...source, values: first.values } : undefined;
  });
  // Only on this screen: nothing here is saved.
  const [chart, setChart] = useState(() => toChartSpec(question.visualization));
  const [view, setView] = useState<ResultView>(chart === undefined ? "table" : "chart");
  const [alerting, setAlerting] = useState(false);
  const [adding, setAdding] = useState(false);
  const [loaded, setLoaded] = useState(question);
  if (loaded !== question) {
    // It was loaded again, for example after signing in again, so it also runs again.
    setLoaded(question);
    if (loaded.version !== question.version) {
      const next = toChartSpec(question.visualization);
      setChart(next);
      if ((next === undefined) !== (toChartSpec(loaded.visualization) === undefined)) {
        setView(next === undefined ? "table" : "chart");
      }
    }
    const resolved = resolveParameters(declarations, values);
    // Unless it was loaded because its answer is already here, whatever was typed meanwhile.
    // If it has parameters that were not sent, nobody here knows which values the answer has.
    const { about } = answer;
    const answered =
      loaded.version !== question.version &&
      about !== undefined &&
      outdatedBy(about, source) === undefined &&
      declarations.every(({ name }) => Object.hasOwn(about.values, name));
    if (resolved.ok && !answered) {
      setAsked({ ...source, values: resolved.values });
    }
  }
  const { id, scheduled = false } = question;
  const schedule = useResource<QuestionSchedule>(scheduled && !isLooking ? schedulePath(id) : undefined);
  const alerts = useResource<QuestionAlerts>(isLooking ? undefined : alertsPath(id));
  const ownAlerts = alerts.data?.alerts ?? [];

  useEffect(() => {
    if (asked !== undefined) {
      const { isFresh = false, ...about } = asked;
      void start(savedRun({ id, scheduled }, about.values, { stored: !isFresh }), about);
    }
  }, [asked, id, scheduled, start]);
  const ran = answer.about?.query;
  const isNewer = typeof ran === "number" && ran > question.version;
  // This page only sends values that its version takes, so another one has other parameters.
  const refusal =
    answer.execution.state === "failed" && ran === question.version ? answer.execution.error.refusal : undefined;
  const hasOtherParameters = refusal !== undefined && parameterRefusals.has(refusal);
  /** The version that was loaded again for its parameters, which happens once. */
  const reloaded = useRef<number>(undefined);
  useEffect(() => {
    if (isNewer) {
      onNewer();
    } else if (hasOtherParameters && reloaded.current !== question.version) {
      reloaded.current = question.version;
      onNewer();
    }
  }, [isNewer, ran, hasOtherParameters, question.version, onNewer]);
  const { execution, outdated } = answerFor(answer, { ...source, declarations, values });
  /** Of the rows on the screen, unless other values were entered since. */
  const stored = outdated === undefined ? answer.stored : undefined;

  useFittingView(execution, chart, view, setView);

  const settling = useSettling();
  const withValues = (
    counted: ParameterInput | undefined,
    send: (body: { values: Readonly<Record<string, SentValue>> }) => void,
  ) => {
    const resolved = resolveParameters(declarations, counted ?? values);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok) {
      send({ values: resolved.values });
    }
  };
  // What is typed first becomes a value, and changes the page.
  const latest = useRef<{
    run: (counted: ParameterInput | undefined) => void;
    exportRows: (counted: ParameterInput | undefined, format: FileFormat) => void;
  }>(undefined);
  useLayoutEffect(() => {
    latest.current = {
      run: (counted) => {
        withValues(counted, (body) => {
          setAsked({ ...source, ...body, isFresh: true });
        });
      },
      exportRows: (counted, format) => {
        withValues(counted, (body) => {
          void startExport(
            exportAs(savedExport(question, body.values, stored), format, toSent(question.visualization.columns)),
          );
        });
      },
    };
  });
  const run = () => {
    settling.settle("run", (counted) => {
      latest.current?.run(counted);
    });
  };

  return (
    <SettlingContext value={settling.context}>
      <QuestionWorkspace
        title={question.name}
        subtitle={question.connection.name}
        execution={execution}
        stored={stored}
        outdated={outdated}
        rowLimit={question.kind === "builder" ? {} : undefined}
        given={summaryOfSent(declarations, answer.about?.values)}
        onRun={run}
        onCancel={cancel}
        view={view}
        onViewChange={setView}
        table={(result) => (
          <TablePane
            result={result}
            label={`Result of ${question.name}`}
            settings={question.visualization.columns}
            open={false}
            onChange={() => undefined}
          />
        )}
        chart={(result) => (
          <WithEvents folderId={question.folder_id}>
            <ChartPane
              result={result}
              label={question.name}
              chart={chart}
              onChange={setChart}
              isFixed
              columns={question.visualization.columns}
            />
          </WithEvents>
        )}
        actions={
          <>
            {user.role !== "viewer" && (
              <Button
                icon="dashboards"
                onClick={() => {
                  setAdding(true);
                }}
              >
                Add to dashboard
              </Button>
            )}
            {!isLooking && (
              <IconButton
                icon="bell"
                label="Alerts"
                onClick={() => {
                  setAlerting(true);
                }}
              />
            )}
            <PrintMenu />
          </>
        }
        resultActions={
          !isLooking && (
            <ResultButtons
              exporting={exporting}
              onExport={(format) => {
                settling.settle("export", (counted) => {
                  latest.current?.exportRows(counted, format);
                });
              }}
            />
          )
        }
        explanation={
          question.kind === "sql" &&
          outdated === undefined && (
            <MissingValues
              declarations={declarations}
              sql={question.sql}
              values={answer.about?.values}
              result={resultOf(execution)}
            />
          )
        }
        runLabel={scheduled ? "Run now" : "Run"}
        notice={
          scheduled || ownAlerts.length > 0 ? (
            <>
              {scheduled && <ScheduleStrip schedule={schedule.data} stored={stored} />}
              {ownAlerts.length > 0 && (
                <AlertStrip
                  alerts={ownAlerts}
                  onOpen={() => {
                    setAlerting(true);
                  }}
                />
              )}
            </>
          ) : undefined
        }
        parameters={
          <>
            {notice}
            {declarations.length > 0 && (
              <ParameterInputs
                parameters={declarations}
                values={values}
                onChange={setValues}
                problems={problems}
                loadList={listsOfQuestion(api, id)}
                hints={outdated === undefined ? hintsFor(declarations, values, answer.periods) : undefined}
                onSubmit={run}
              />
            )}
          </>
        }
      />
      {user.role !== "viewer" && (
        <AddToDashboard
          open={adding}
          question={question}
          onClose={() => {
            setAdding(false);
          }}
          onMoved={onNewer}
        />
      )}
      {!isLooking && (
        <AlertsDialog
          open={alerting}
          questionId={id}
          questionName={question.name}
          result={resultOf(execution)}
          axis={toAxis(question.visualization)}
          onClose={() => {
            setAlerting(false);
            alerts.reload();
          }}
        />
      )}
    </SettlingContext>
  );
}

/** With nothing to print, there is nothing in it. */
function PrintMenu() {
  return use(PrintContext) === undefined ? null : (
    <Menu label="Question" trigger={(props) => <IconButton {...props} icon="more" label="More for this question" />}>
      <PrintItem />
    </Menu>
  );
}
