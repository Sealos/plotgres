import { type ReactNode, useEffect, useMemo, useState } from "react";

import type { Question } from "../api/types";
import { ParameterInputs } from "../editor/Parameters";
import { answerFor, outdatedBy } from "../runs/answer";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { type ParameterInput, resolveParameters } from "../sql/parameters";
import { IconButton } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { QuestionWorkspace, type ResultView } from "../workspace/QuestionWorkspace";
import { ChartPane } from "./ChartPane";
import { toDeclaration } from "./draft";
import { toChartSpec } from "./visualization";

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
  const { answer, start, cancel } = useRun();
  const { exporting, start: startExport } = useExport();
  const declarations = useMemo(() => question.parameters.map(toDeclaration), [question]);
  const [values, setValues] = useState<ParameterInput>({});
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  const source = { connectionId: question.connection.id, query: question.version };
  /** The last run. The first one has the defaults. */
  const [asked, setAsked] = useState(() => {
    const defaults = resolveParameters(declarations, {});
    return defaults.ok ? { ...source, values: defaults.values } : undefined;
  });
  // Only on this screen: nothing here is saved.
  const [chart, setChart] = useState(() => toChartSpec(question.visualization));
  const [loaded, setLoaded] = useState(question);
  if (loaded !== question) {
    // It was loaded again, for example after signing in again, so it also runs again.
    setLoaded(question);
    if (loaded.version !== question.version) {
      setChart(toChartSpec(question.visualization));
    }
    const resolved = resolveParameters(declarations, values);
    // Unless it was loaded because its answer is already here.
    const answered =
      loaded.version !== question.version && answer.about !== undefined && outdatedBy(answer.about, { ...source, declarations, values }) === undefined;
    if (resolved.ok && !answered) {
      setAsked({ ...source, values: resolved.values });
    }
  }
  const [view, setView] = useState<ResultView>(chart === undefined ? "table" : "chart");
  const path = `/api/questions/${question.id}`;

  useEffect(() => {
    if (asked !== undefined) {
      void start({ path: `${path}/run`, body: { values: asked.values } }, asked);
    }
  }, [asked, path, start]);
  const ran = answer.about?.query;
  const isNewer = typeof ran === "number" && ran > question.version;
  useEffect(() => {
    if (isNewer) {
      onNewer();
    }
  }, [isNewer, ran, onNewer]);
  const { execution, outdated } = answerFor(answer, { ...source, declarations, values });

  const withValues = (send: (body: { values: Readonly<Record<string, string | null>> }) => void) => {
    const resolved = resolveParameters(declarations, values);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok) {
      send({ values: resolved.values });
    }
  };
  const run = () => { withValues((body) => { setAsked({ ...source, ...body }); }); };

  return (
    <QuestionWorkspace
      title={question.name}
      subtitle={question.connection.name}
      execution={execution}
      outdated={outdated}
      onRun={run}
      onCancel={cancel}
      view={view}
      onViewChange={setView}
      chart={(result) => <ChartPane result={result} label={question.name} chart={chart} onChange={setChart} />}
      actions={
        <IconButton
          icon="download"
          label="Export as CSV"
          pending={exporting}
          onClick={() => { withValues((body) => { void startExport({ path: `${path}/export`, body }); }); }}
        />
      }
      parameters={
        <>
          {notice}
          {declarations.length > 0 && (
            <ParameterInputs parameters={declarations} values={values} onChange={setValues} problems={problems} onSubmit={run} />
          )}
        </>
      }
    />
  );
}
