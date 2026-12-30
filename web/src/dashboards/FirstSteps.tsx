import type { ReactNode } from "react";
import { Link } from "react-router";

import type { ConnectionSummary, DashboardSummary, Named, QuestionSummary } from "../api/types";
import { guide } from "../app/guide";
import { LinkButton } from "../app/LinkButton";
import { opening } from "../app/opening";
import { canEdit, newQuestionPath } from "../connections/access";
import type { Role } from "../shell/navigation";
import { Button, cx, Icon, IconButton } from "../ui";
import styles from "./FirstSteps.module.css";
import type { Showing } from "./showing";

/** What there is, as far as this person may see it. */
export interface Existing {
  role: Role;
  connections: readonly ConnectionSummary[];
  questions: readonly QuestionSummary[];
  dashboards: readonly DashboardSummary[];
  /** Only administrators learn it. Undefined if it could not be found out. */
  showing?: Showing | undefined;
}

export interface Step {
  name: "connect" | "ask" | "show" | "share";
  done: boolean;
}

/** The steps that this person may do, from a new installation to a dashboard that a colleague saw. None if nothing is left of them. */
export function stepsFor({ role, connections, questions, dashboards, showing }: Existing): readonly Step[] {
  const connects = role === "administrator";
  const asks = connects || (role === "editor" && connections.some(({ access }) => canEdit("builder", access)));
  const shows = role !== "viewer" && (asks || questions.length > 0);
  const steps: readonly Step[] = [
    ...(connects ? [{ name: "connect", done: connections.length > 0 } as const] : []),
    ...(asks ? [{ name: "ask", done: questions.length > 0 } as const] : []),
    ...(shows
      ? [{ name: "show", done: dashboards.some((dashboard) => dashboard.has_questions === true) } as const]
      : []),
  ];
  const isLeft = steps.some(({ done }) => !done);
  if (!connects) {
    return isLeft ? steps : [];
  }
  if (showing === undefined) {
    // It cannot be ticked off then, and must not look as if it were open.
    return isLeft ? steps : [];
  }
  return isLeft || !showing.seen ? [...steps, { name: "share", done: showing.seen }] : [];
}

const titles: Record<Step["name"], string> = {
  connect: "Connect a database",
  ask: "Ask a question",
  show: "Put it on a dashboard",
  share: "Share it with a teammate",
};

/** What is missing until somebody else sees a dashboard, and what to press. */
function shareWith(
  { others, dashboard, has_access: hasAccess }: Showing,
  ownPrivate: Named | undefined,
): { text: string; action: ReactNode } {
  const open = (id: string, label: string) => (
    <LinkButton to={`/dashboards/${id}`} state={opening("share")} variant="primary">
      {label}
    </LinkButton>
  );
  if (!others) {
    return {
      text: "Nobody else has an account yet. Add a person, and choose which data they can see.",
      action: (
        <LinkButton to="/users" state={opening("add-user")} variant="primary">
          Add a user
        </LinkButton>
      ),
    };
  }
  if (dashboard === null) {
    return ownPrivate === undefined
      ? {
          text: "No dashboard in a team folder shows a question now. Put one on it first.",
          action: (
            <LinkButton to="/library" variant="primary">
              Open the library
            </LinkButton>
          ),
        }
      : {
          text: `${ownPrivate.name} is in your personal folder, so only administrators can open it. Move it to a team folder.`,
          action: open(ownPrivate.id, `Share ${ownPrivate.name}`),
        };
  }
  const { name } = dashboard;
  return hasAccess
    ? {
        text: `Send a teammate the address of ${name}. This step is done when they have opened it and seen a result.`,
        action: open(dashboard.id, `Share ${name}`),
      }
    : {
        text: `Nobody else has access to the data of ${name}, so its cards would be empty for them.`,
        action: open(dashboard.id, "Give access"),
      };
}

interface FirstStepsProps {
  steps: readonly Step[];
  /** Whether this person may import from another product. */
  canImport: boolean;
  showing: Showing | undefined;
  /** One with a question that only this person and administrators can open. */
  ownPrivate: Named | undefined;
  /** One without a question on it, to go on with. */
  emptyDashboard: DashboardSummary | undefined;
  onNewDashboard: () => void;
  onDismiss: () => void;
}

export function FirstSteps({
  steps,
  canImport,
  showing,
  ownPrivate,
  emptyDashboard,
  onNewDashboard,
  onDismiss,
}: FirstStepsProps) {
  const next = steps.find(({ done }) => !done)?.name;
  const share = showing === undefined ? undefined : shareWith(showing, ownPrivate);
  const importing = canImport && (
    <p>
      Coming from Metabase or Redash? <Link to="/import">Import your questions</Link>
    </p>
  );
  const texts: Record<Step["name"], ReactNode> = {
    connect: (
      <>
        Any PostgreSQL database that this server can reach. Use a{" "}
        <a href={guide("security/#a-read-only-role-for-your-data")} target="_blank" rel="noreferrer">
          read-only database user
        </a>
        , which can read your data and change nothing.
      </>
    ),
    ask: "Choose a table, then filter and summarize it, or write SQL. Save the question.",
    show: "A dashboard shows the results of several questions together.",
    share:
      (next === "share" ? share?.text : undefined) ??
      "Send them the address. They see the data that you give them access to.",
  };
  /** Other ways, below the button. */
  const more: Partial<Record<Step["name"], ReactNode>> = {
    connect: (
      <>
        <p>
          No database at hand?{" "}
          <a href={guide("getting-started/#the-example")} target="_blank" rel="noreferrer">
            Use example data
          </a>
        </p>
        {importing}
      </>
    ),
    ask: importing,
  };
  const actions: Record<Step["name"], ReactNode> = {
    connect: (
      <LinkButton to="/connections/new" variant="primary">
        Connect a database
      </LinkButton>
    ),
    ask: (
      <LinkButton to={newQuestionPath("builder")} variant="primary">
        Ask a question
      </LinkButton>
    ),
    show:
      emptyDashboard === undefined ? (
        <Button variant="primary" onClick={onNewDashboard}>
          Create a dashboard
        </Button>
      ) : (
        <LinkButton to={`/dashboards/${emptyDashboard.id}/edit`} variant="primary">
          Add a question to {emptyDashboard.name}
        </LinkButton>
      ),
    share: (
      <>
        {share?.action}{" "}
        <Button variant="quiet" onClick={onDismiss}>
          I work alone
        </Button>
      </>
    ),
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
              <h3>
                {titles[name]}
                {done && <span className="visually-hidden"> (done)</span>}
              </h3>
              {!done && <p>{texts[name]}</p>}
              {name === next && <div className={styles.action}>{actions[name]}</div>}
              {name === next && more[name] !== undefined && <div className={styles.more}>{more[name]}</div>}
            </div>
          </li>
        ))}
      </ol>
    </section>
  );
}
