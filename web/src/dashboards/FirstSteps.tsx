import type { ReactNode } from "react";

import type { ConnectionSummary, DashboardSummary, QuestionSummary } from "../api/types";
import { LinkButton } from "../app/LinkButton";
import { canEdit, newQuestionPath } from "../connections/access";
import type { Role } from "../shell/navigation";
import { Button, cx, Icon, IconButton } from "../ui";
import styles from "./FirstSteps.module.css";

/** What there is, as far as this person may see it. */
export interface Existing {
  role: Role;
  connections: readonly ConnectionSummary[];
  questions: readonly QuestionSummary[];
  dashboards: readonly DashboardSummary[];
}

export interface Step {
  name: "connect" | "ask" | "show";
  done: boolean;
}

/** The steps that this person may do, from a new installation to a dashboard. None if nothing is left of them. */
export function stepsFor({ role, connections, questions, dashboards }: Existing): readonly Step[] {
  const connects = role === "administrator";
  const asks = connects || (role === "editor" && connections.some(({ access }) => canEdit("builder", access)));
  const shows = role !== "viewer" && (asks || questions.length > 0);
  const steps: readonly Step[] = [
    ...(connects ? [{ name: "connect", done: connections.length > 0 } as const] : []),
    ...(asks ? [{ name: "ask", done: questions.length > 0 } as const] : []),
    ...(shows ? [{ name: "show", done: dashboards.some((dashboard) => dashboard.has_questions === true) } as const] : []),
  ];
  return steps.every(({ done }) => done) ? [] : steps;
}

const words: Record<Step["name"], { title: string; text: string }> = {
  connect: { title: "Connect a database", text: "Any PostgreSQL that this server can reach, with a user that can only read." },
  ask: { title: "Ask a question", text: "Choose a table, then filter and summarize it, or write SQL. Save the answer." },
  show: { title: "Put it on a dashboard", text: "A dashboard shows the answers of several questions together." },
};

const dismissedKey = (userId: string) => `plotgres.steps.${userId}`;

export function readDismissed(userId: string): boolean {
  try {
    return localStorage.getItem(dismissedKey(userId)) !== null;
  } catch {
    return false; // Storage is blocked.
  }
}

export function noteDismissed(userId: string) {
  try {
    localStorage.setItem(dismissedKey(userId), "dismissed");
  } catch {
    // Storage is blocked: they stay away until the page is loaded again.
  }
}

interface FirstStepsProps {
  steps: readonly Step[];
  /** One without a question on it, to go on with. */
  emptyDashboard: DashboardSummary | undefined;
  onNewDashboard: () => void;
  onDismiss: () => void;
}

export function FirstSteps({ steps, emptyDashboard, onNewDashboard, onDismiss }: FirstStepsProps) {
  const next = steps.find(({ done }) => !done)?.name;
  const actions: Record<Step["name"], ReactNode> = {
    connect: <LinkButton to="/connections/new" variant="primary">Connect a database</LinkButton>,
    ask: <LinkButton to={newQuestionPath("builder")} variant="primary">Ask a question</LinkButton>,
    show: emptyDashboard === undefined
      ? <Button variant="primary" onClick={onNewDashboard}>Create a dashboard</Button>
      : <LinkButton to={`/dashboards/${emptyDashboard.id}/edit`} variant="primary">Add a question to {emptyDashboard.name}</LinkButton>,
  };
  return (
    <section aria-labelledby="first-steps" className={styles.steps}>
      <header>
        <h2 id="first-steps">First steps</h2>
        <IconButton icon="close" label="Hide the first steps" onClick={onDismiss} />
      </header>
      <ol>
        {steps.map(({ name, done }, index) => (
          <li key={name} className={cx(done && styles.done)} aria-current={name === next ? "step" : undefined}>
            <span className={styles.mark}>{done ? <Icon name="check" /> : index + 1}</span>
            <div>
              <h3>{words[name].title}{done && <span className="visually-hidden"> (done)</span>}</h3>
              {!done && <p>{words[name].text}</p>}
              {name === next && <div className={styles.action}>{actions[name]}</div>}
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}
