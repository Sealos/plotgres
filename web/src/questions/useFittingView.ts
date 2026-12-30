import { useState } from "react";

import type { ResultSet } from "../results/resultSet";
import type { Execution } from "../workspace/execution";
import type { ResultView } from "../workspace/QuestionWorkspace";
import { hasColumnsOf, type NamedChartSpec } from "./visualization";

/**
 * Shows a new result as a table if it lacks the columns of the chart, for example because the query
 * was rewritten. The settings of the chart stay, and say what is missing.
 */
export function useFittingView(
  execution: Execution,
  chart: NamedChartSpec | undefined,
  view: ResultView,
  setView: (view: ResultView) => void,
) {
  const [seen, setSeen] = useState<ResultSet>();
  const result = execution.state === "succeeded" ? execution.result : undefined;
  if (result !== undefined && result !== seen) {
    setSeen(result);
    if (view === "chart" && chart !== undefined && !hasColumnsOf(result, chart)) {
      setView("table");
    }
  }
}
