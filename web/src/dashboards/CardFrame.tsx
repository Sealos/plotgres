import { type ReactNode, useMemo } from "react";
import { Link } from "react-router";

import type { Card, Question } from "../api/types";
import { toChartSpec } from "../questions/chartSpec";
import { FormattedText, type TextLink } from "../richtext/FormattedText";
import { StoredAge } from "../schedules/ScheduleStrip";
import { cx, ErrorBoundary, LoadingState } from "../ui";
import { Answer } from "../workspace/Answer";
import styles from "./CardFrame.module.css";
import { CardResult } from "./CardResult";
import { lowest } from "./grid";
import { type CardRun, newestQuestion, runFor } from "./useCardRuns";

/** What a card shows, whether it is saved or not. */
export type CardContent = Pick<Card, "kind" | "status" | "title" | "body" | "format" | "question">;

/** A card with the question that its answer belongs to. */
export const withAnswer = <Card extends CardContent>(card: Card, run: CardRun | undefined): Card =>
  card.question === undefined ? card : { ...card, question: newestQuestion(card.question, run) };

/** The title of a card: its own, or the name of its question. */
export function titleOf({ status, title = "", question }: CardContent): string {
  if (status === "no_access") {
    return "No access";
  }
  if (status === "question_deleted") {
    return "Question deleted";
  }
  if (status === "question_archived") {
    return "Question in the archive";
  }
  return title === "" ? (question?.name ?? "") : title;
}

/** Names a card where its title is not enough, such as for its buttons. */
export function nameOf(card: CardContent): string {
  const title = titleOf(card);
  return title === "" ? "Text" : title;
}

interface CardFrameProps {
  /** With the question of its answer, see withAnswer. */
  card: CardContent;
  run: CardRun | undefined;
  /** Replaces the title, for example with a link. */
  heading?: ReactNode;
  /** Whether to say if the rows were stored before, and when. */
  showsAge?: boolean;
  /** The names of administrators, if the person has no access to a card. */
  ask?: readonly string[] | undefined;
  /** Its height in rows. */
  height?: number;
  /** Which filters do not act on it, see describeUnfiltered. */
  unfiltered?: string | undefined;
  /** Buttons beside the title. */
  actions?: ReactNode;
}

/** A card with its content. What goes wrong stays inside. */
export function CardFrame({
  card,
  run: last,
  heading,
  showsAge = false,
  height = Infinity,
  ask,
  unfiltered,
  actions,
}: CardFrameProps) {
  const run = card.question && runFor(last, card.question);
  const title = titleOf(card);
  const isLow = height <= lowest;
  const description = card.status === "ready" ? card.question?.description : undefined;
  return (
    <section
      className={styles.card}
      data-kind={card.kind}
      data-low={isLow || undefined}
      aria-label={nameOf(card)}
      aria-busy={last?.refreshing === true}
    >
      {(title !== "" || actions !== undefined) && (
        <header className={styles.header}>
          <h2 title={title}>{heading ?? title}</h2>
          {isLow && unfiltered !== undefined && (
            <span title={unfiltered} className={cx(styles.age, styles.beside)}>
              {unfiltered}
            </span>
          )}
          {showsAge && run?.execution.state === "succeeded" && (
            <span className={styles.age}>{run.stored === undefined ? "Live" : <StoredAge stored={run.stored} />}</span>
          )}
          {/* What its author wrote about it, such as what it leaves out. */}
          {description !== undefined && description !== "" && <p title={description}>{description}</p>}
          {actions}
        </header>
      )}
      <div className={styles.content} data-outdated={last?.outdated === true || undefined}>
        <ErrorBoundary title="This card cannot be shown" resetKey={run?.execution}>
          <Content card={card} run={run} ask={ask} />
        </ErrorBoundary>
      </div>
      {!isLow && unfiltered !== undefined && (
        <p title={unfiltered} className={styles.unfiltered}>
          {unfiltered}
        </p>
      )}
      {run?.refreshing === true && run.execution.state !== "running" && (
        <div className={styles.refreshing} aria-hidden="true" />
      )}
    </section>
  );
}

/** Pages of Plotgres open here, and everything else in a new tab of the browser. */
const PageLink: TextLink = ({ address, children }) =>
  address.startsWith("/") ? (
    <Link to={address}>{children}</Link>
  ) : (
    <a href={address} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  );

function Content({ card, run, ask = [] }: Pick<CardFrameProps, "card" | "run" | "ask">) {
  if (card.status === "no_access") {
    return (
      <p
        className={styles.note}
      >{`You do not have access to the data of this card. ${ask.length === 0 ? "An administrator" : ask.join(" or ")} can give it to you.`}</p>
    );
  }
  if (card.status === "question_deleted") {
    return <p className={styles.note}>The question of this card was deleted. An editor can remove the card.</p>;
  }
  if (card.status === "question_archived") {
    return (
      <p className={styles.note}>
        The question of this card is in the archive. An editor can restore it in the library, or remove the card.
      </p>
    );
  }
  if (card.kind === "text") {
    return card.format === "markdown" ? (
      <div className={styles.formatted}>
        <FormattedText text={card.body ?? ""} link={PageLink} titled={titleOf(card) !== ""} />
      </div>
    ) : (
      <p className={styles.text}>{card.body}</p>
    );
  }
  return card.question === undefined ? null : (
    <QuestionContent question={card.question} title={nameOf(card)} run={run} />
  );
}

function QuestionContent({ question, title, run }: { question: Question; title: string; run: CardRun | undefined }) {
  const spec = useMemo(() => toChartSpec(question.visualization), [question]);
  if (run === undefined) {
    return <LoadingState shape={spec === undefined ? "rows" : "bars"}>Waiting to run</LoadingState>;
  }
  return (
    <Answer
      execution={run.execution}
      shape={spec === undefined ? "rows" : "bars"}
      draw={(result) => (
        <CardResult result={result} spec={spec} columns={question.visualization.columns} title={title} />
      )}
    />
  );
}
