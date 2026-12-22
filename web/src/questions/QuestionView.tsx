import { useEffect, useMemo, useState } from "react";

import type { Question } from "../api/types";
import { ParameterInputs } from "../editor/Parameters";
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
export function QuestionView({ question }: { question: Question }) {
  usePageTitle(question.name);
  const { execution, start, cancel } = useRun();
  const { exporting, start: startExport } = useExport();
  const declarations = useMemo(() => question.parameters.map(toDeclaration), [question]);
  const [values, setValues] = useState<ParameterInput>({});
  const [problems, setProblems] = useState<Readonly<Record<string, string>>>();
  // Only on this screen: nothing here is saved.
  const [chart, setChart] = useState(() => toChartSpec(question.visualization));
  const [view, setView] = useState<ResultView>(chart === undefined ? "table" : "chart");
  const path = `/api/questions/${question.id}`;

  useEffect(() => {
    const defaults = resolveParameters(declarations, {});
    if (defaults.ok) {
      void start({ path: `${path}/run`, body: { values: defaults.values } });
    }
  }, [declarations, path, start]);

  const withValues = (send: (body: object) => void) => {
    const resolved = resolveParameters(declarations, values);
    setProblems(resolved.ok ? undefined : resolved.problems);
    if (resolved.ok) {
      send({ values: resolved.values });
    }
  };
  const run = () => { withValues((body) => { void start({ path: `${path}/run`, body }); }); };

  return (
    <QuestionWorkspace
      title={question.name}
      subtitle={question.connection.name}
      execution={execution}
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
        declarations.length === 0 ? undefined : (
          <ParameterInputs parameters={declarations} values={values} onChange={setValues} problems={problems} onSubmit={run} />
        )
      }
    />
  );
}
