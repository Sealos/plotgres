import type { CSSProperties } from "react";
import { Link } from "react-router";

import type { Card } from "../api/types";
import { IconButton } from "../ui";
import { CardFrame, nameOf, titleOf, withAnswer } from "./CardFrame";
import styles from "./DashboardView.module.css";
import { gap, gridColumns, rowHeight } from "./grid";
import type { CardRun } from "./useCardRuns";

interface DashboardViewProps {
  cards: readonly Card[];
  runs: ReadonlyMap<string, CardRun>;
  /** See Dashboard. */
  ask?: readonly string[] | undefined;
  /** Runs a card whose result can be stored. */
  onRunNow?: (key: string) => void;
}

const gridStyle = { "--columns": gridColumns, "--row": `${String(rowHeight)}px`, "--gap": `${String(gap)}px` } as CSSProperties;

/** The cards at their places. On phones one below the other, in reading order. */
export function DashboardView({ cards, runs, ask, onRunNow }: DashboardViewProps) {
  const inOrder = [...cards].sort((a, b) => a.y - b.y || a.x - b.x);
  // Next to stored ones, it matters which are not.
  const isMixed = cards.some(({ id }) => runs.get(id)?.stored !== undefined);
  return (
    <div className={styles.grid} style={gridStyle}>
      {inOrder.map((saved) => withAnswer(saved, runs.get(saved.id))).map((card) => (
        <div
          key={card.id}
          className={styles.place}
          data-kind={card.kind}
          style={{ "--x": card.x + 1, "--y": card.y + 1, "--width": card.width, "--height": card.height } as CSSProperties}
        >
          <CardFrame
            card={card}
            run={runs.get(card.id)}
            showsAge={isMixed}
            ask={ask}
            actions={card.question?.scheduled === true ? (
              <IconButton icon="refresh" label={`Run ${nameOf(card)} now`} pending={runs.get(card.id)?.refreshing === true} onClick={() => { onRunNow?.(card.id); }} />
            ) : undefined}
            heading={card.question === undefined ? undefined : <Link to={`/questions/${card.question.id}`}>{titleOf(card)}</Link>}
          />
        </div>
      ))}
    </div>
  );
}
