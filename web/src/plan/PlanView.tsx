import { type CSSProperties, useMemo } from "react";

import { cx, ErrorState, Icon } from "../ui";
import { formatCount, type PlanStep, readPlan, type TableRows } from "./plan";
import styles from "./PlanView.module.css";

interface PlanViewProps {
  /** The parsed JSON that EXPLAIN (FORMAT JSON, VERBOSE) returned. Only VERBOSE names the schemas of tables. */
  plan: unknown;
  /** Lets it warn about large tables without ANALYZE. Memoise it. */
  tableRows?: TableRows;
}

const milliseconds = (value: number) =>
  `${value.toLocaleString("en", { maximumFractionDigits: value < 10 ? 2 : 0 })} ms`;

/** The share of a step in the whole, from 0 to 1. */
function shareOf(step: PlanStep, plan: { measured: boolean; steps: readonly PlanStep[] }): number {
  const own = ({ actual }: PlanStep) => actual?.ownTime ?? 0;
  const total = plan.steps.reduce((sum, other) => sum + own(other), 0);
  return total === 0 ? 0 : own(step) / total;
}

/**
 * The steps of a plan, each above those whose rows it uses. Without ANALYZE there are
 * only estimates, and the headings say so.
 */
export function PlanView({ plan: json, tableRows }: PlanViewProps) {
  const plan = useMemo(() => readPlan(json, tableRows), [json, tableRows]);
  if (plan === undefined) {
    return (
      <ErrorState title="The plan cannot be shown">
        PostgreSQL did not answer with a plan in the JSON format.
      </ErrorState>
    );
  }
  const { measured, approximate, steps, planningTime, executionTime } = plan;
  const timed = steps.some(({ actual }) => actual?.time !== undefined);
  const warnings = steps.reduce((sum, step) => sum + step.warnings.length, 0);
  return (
    <div className={styles.view}>
      <p className={styles.summary}>
        {measured ? (
          <>
            <strong>Measured with ANALYZE, which ran the query.</strong>
            {executionTime !== undefined && ` It took ${milliseconds(executionTime)}`}
            {planningTime !== undefined && `, and ${milliseconds(planningTime)} to plan`}
            {executionTime !== undefined && "."}
            {approximate && " Own times are approximate, because PostgreSQL does not say which step ran a subquery."}
          </>
        ) : (
          <>
            <strong>Estimates only. The query did not run.</strong> Costs have no unit and serve to compare steps.
          </>
        )}
        {warnings > 0 && ` ${String(warnings)} ${warnings === 1 ? "warning" : "warnings"}.`}
      </p>
      <table className={styles.plan} aria-label="Steps of the plan">
        <thead>
          <tr>
            <th scope="col">Step</th>
            {timed && (
              <th scope="col" title="Without the steps below it">
                Own time
              </th>
            )}
            {timed && (
              <th scope="col" title="With the steps below it">
                Total time
              </th>
            )}
            {measured && <th scope="col">Rows</th>}
            <th scope="col">Estimated rows</th>
            <th scope="col" title="With the steps below it">
              Cost
            </th>
          </tr>
        </thead>
        <tbody>
          {steps.map((step, index) => (
            // The order of the steps is all that identifies them.
            <Step key={index} step={step} share={shareOf(step, plan)} measured={measured} timed={timed} />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Step({ step, share, measured, timed }: { step: PlanStep; share: number; measured: boolean; timed: boolean }) {
  const { depth, title, details, totalCost, estimatedRows, actual, warnings } = step;
  const ran = actual !== undefined && actual.loops > 0;
  const wrong = warnings.some(({ kind }) => kind === "misestimate");
  const each = ran && actual.loops > 1 && <span className={styles.runs}> × {formatCount(actual.loops)} runs</span>;
  return (
    <tr>
      <th scope="row" style={{ "--depth": depth } as CSSProperties}>
        <div className={styles.step}>
          <span className="visually-hidden">Level {depth + 1}: </span>
          <span className={styles.title}>{title}</span>
          {actual?.loops === 0 && <span className={styles.runs}> never ran</span>}
          {details.map((detail) => (
            <code key={detail} className={styles.detail}>
              {detail}
            </code>
          ))}
          {warnings.map(({ kind, message }) => (
            <p key={kind} className={styles.warning}>
              <Icon name="warning" size={14} />
              <span>
                <span className="visually-hidden">Warning: </span>
                {message}
              </span>
            </p>
          ))}
        </div>
      </th>
      {timed && (
        <td data-label="Own time">
          {ran && actual.ownTime !== undefined && (
            <>
              <span className={styles.bar} aria-hidden="true">
                <span style={{ width: `${String(share * 100)}%` }} />
              </span>
              {milliseconds(actual.ownTime)}
            </>
          )}
        </td>
      )}
      {timed && <td data-label="Total time">{ran && actual.time !== undefined && milliseconds(actual.time)}</td>}
      {measured && (
        <td data-label="Rows" className={cx(wrong && styles.wrong)}>
          {ran && formatCount(actual.rows)}
          {each}
        </td>
      )}
      <td data-label="Estimated rows" className={cx(wrong && styles.wrong)}>
        {estimatedRows !== undefined && formatCount(estimatedRows)}
      </td>
      <td data-label="Cost">{totalCost !== undefined && formatCount(totalCost)}</td>
    </tr>
  );
}
