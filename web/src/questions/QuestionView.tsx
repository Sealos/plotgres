import { type ReactNode, useEffect, useMemo, useState } from "react";

import type { Question } from "../api/types";
import { ParameterInputs } from "../editor/Parameters";
import { useExport } from "../runs/useExport";
import { useRun } from "../runs/useRun";
import { areSent, type ParameterInput, resolveParameters } from "../sql/parameters";
import { IconButton } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { QuestionWorkspace, type ResultView } from "../workspace/QuestionWorkspace";
import { ChartPane } from "./ChartPane";
import { toDeclaration } from "./draft";
import { toChartSpec } from "./visualization";

/** The answer of a question, for people who may run it but not see or change its SQL. */
export function QuestionView({ question, notice }: { question: Question; /** Above the answer. */ notice?: ReactNode }) {
  usePageTitle(question.name);
  const { execution, start, cancel } = useRun();
  const { exporting, start: startExport } = useExport();
  const declarations = useMemo(() => question.parameters.map(toDeclaration), [question]);
  const [values, setValues] = useState<ParameterInput>({});
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  /** The last run, to whose values the rows belong. The first one has the defaults. */
  const [asked, setAsked] = useState(() => {
    const defaults = resolveParameters(declarations, {});
    return defaults.ok ? { values: defaults.values } : undefined;
  });
  const [loaded, setLoaded] = useState(question);
  if (loaded !== question) {
    // It was loaded again, for example after signing in again, so it also runs again.
    setLoaded(question);
    const resolved = resolveParameters(declarations, values);
    if (resolved.ok) {
      setAsked({ values: resolved.values });
    }
  }
  // Only on this screen: nothing here is saved.
  const [chart, setChart] = useState(() => toChartSpec(question.visualization));
  const [view, setView] = useState<ResultView>(chart === undefined ? "table" : "chart");
  const path = `/api/questions/${question.id}`;

  useEffect(() => {
    if (asked !== undefined) {
      void start({ path: `${path}/run`, body: asked });
    }
  }, [asked, path, start]);

  const withValues = (send: (body: { values: Readonly<Record<string, string | null>> }) => void) => {
    const resolved = resolveParameters(declarations, values);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok) {
      send({ values: resolved.values });
    }
  };
  const run = () => { withValues(setAsked); };

  return (
    <QuestionWorkspace
      title={question.name}
      subtitle={question.connection.name}
      execution={execution}
      outdated={asked !== undefined && !areSent(declarations, values, asked.values)}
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
